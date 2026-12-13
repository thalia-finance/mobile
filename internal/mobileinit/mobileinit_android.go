// Copyright 2014 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package mobileinit

/*
To view the log output run:
adb logcat GoLog:I *:S
*/

// Android redirects stdout and stderr to /dev/null.
// As these are common debugging utilities in Go,
// we redirect them to logcat.
//
// Unfortunately, logcat is line oriented, so we must buffer.

/*
#cgo LDFLAGS: -landroid -llog

#include <android/log.h>
#include <errno.h>
#include <pthread.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

#define LOG_SIZE 1024 // matches android/log.h.
#define LOG_TAG "GoLog"

struct drain_args {
	int fd;
	int prio;
};

// drain_pipe sends each line read from fd to logcat until the pipe closes.
static void* drain_pipe(void* p) {
	struct drain_args a = *(struct drain_args*)p;
	free(p);
	char buf[LOG_SIZE];
	char line[LOG_SIZE];
	size_t n = 0;
	for (;;) {
		ssize_t r = read(a.fd, buf, sizeof(buf));
		if (r < 0 && errno == EINTR) {
			continue;
		}
		if (r <= 0) {
			break;
		}
		for (ssize_t i = 0; i < r; i++) {
			if (buf[i] == '\n' || n == LOG_SIZE - 1) {
				line[n] = 0;
				__android_log_write(a.prio, LOG_TAG, line);
				n = 0;
				if (buf[i] == '\n') {
					continue;
				}
			}
			line[n++] = buf[i];
		}
	}
	if (n > 0) {
		line[n] = 0;
		__android_log_write(a.prio, LOG_TAG, line);
	}
	close(a.fd);
	return NULL;
}

// start_drain starts a detached thread that drains fd to logcat at prio.
// It returns 0, or an errno value when the thread cannot start.
static int start_drain(int fd, int prio) {
	struct drain_args* a = malloc(sizeof(*a));
	if (a == NULL) {
		return ENOMEM;
	}
	a->fd = fd;
	a->prio = prio;
	pthread_t t;
	int err = pthread_create(&t, NULL, drain_pipe, a);
	if (err != 0) {
		free(a);
		return err;
	}
	pthread_detach(t);
	return 0;
}
*/
import "C"

import (
	"fmt"
	"log"
	"syscall"
	"unsafe"
)

var ctag = C.CString(C.LOG_TAG)

type infoWriter struct{}

func (infoWriter) Write(p []byte) (n int, err error) {
	cstr := C.CString(string(p))
	C.__android_log_write(C.ANDROID_LOG_INFO, ctag, cstr)
	C.free(unsafe.Pointer(cstr))
	return len(p), nil
}

// redirect points fd at a pipe that a C thread drains to logcat. The drain
// must not be a goroutine: a fatal Go error stops every goroutine and then
// writes its traceback to fd 2. Once that fills the pipe, the runtime blocks
// in write forever and the process hangs instead of crashing
// (thalia-finance/thalia-app#1654).
func redirect(fd int, priority C.int) {
	// Raw fds, not os.Pipe: an *os.File read end is non-blocking until Fd(),
	// and drain_pipe stops on EAGAIN. Its finalizer also closes the fd once
	// the *os.File is dropped, and the C thread reads this fd for good.
	var p [2]int
	if err := syscall.Pipe2(p[:], syscall.O_CLOEXEC); err != nil {
		panic(err)
	}
	if err := syscall.Dup3(p[1], fd, 0); err != nil {
		panic(err)
	}
	if err := syscall.Close(p[1]); err != nil {
		panic(err)
	}
	if errno := C.start_drain(C.int(p[0]), priority); errno != 0 {
		panic(fmt.Errorf("start log drain for fd %d: %w", fd,
			syscall.Errno(errno)))
	}
}

func init() {
	log.SetOutput(infoWriter{})
	// android logcat includes all of log.LstdFlags
	log.SetFlags(log.Flags() &^ log.LstdFlags)

	redirect(syscall.Stderr, C.ANDROID_LOG_ERROR)
	redirect(syscall.Stdout, C.ANDROID_LOG_INFO)
}
