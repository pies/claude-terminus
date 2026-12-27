package ui

/*
#cgo pkg-config: glib-2.0
#include <glib.h>
#include <stdatomic.h>
#include <unistd.h>

// The main loop waits for events in a poll function: between two calls of it, it works. That
// tells how long it is busy, and costs nothing while it waits.
static GPollFunc real_poll;
static _Atomic gint64 busy_since; // 0: it waits
static _Atomic int long_ones;
static _Atomic gint64 last_long;
static gint64 limit;
static _Atomic int asleep; // the watcher waits to be woken
static int wake_fd;

static gint timed_poll(GPollFD *fds, guint n, gint timeout) {
	gint64 since = busy_since, now = g_get_monotonic_time();
	if (since && now - since > limit) {
		last_long = now - since;
		long_ones++;
	}
	busy_since = 0;
	gint r = real_poll(fds, n, timeout);
	busy_since = g_get_monotonic_time();
	if (atomic_exchange(&asleep, 0) && write(wake_fd, "", 1) < 0) {} // it is empty: there is room
	return r;
}

static void time_loop(gint64 l, int fd) {
	limit = l;
	wake_fd = fd;
	real_poll = g_main_context_get_poll_func(NULL);
	g_main_context_set_poll_func(NULL, timed_poll);
}

static gint64 busy(void) {
	gint64 since = busy_since;
	return since ? g_get_monotonic_time() - since : 0;
}

// may_sleep says whether the watcher is to wait for a byte: not when the loop is busy by now.
static int may_sleep(void) {
	asleep = 1;
	return !busy_since || !atomic_exchange(&asleep, 0);
}

static int long_count(void) { return long_ones; }
static gint64 long_last(void) { return last_long; }
*/
import "C"

import (
	"log/slog"
	"os"
	"time"

	"claude-terminus/internal/inspect"
)

// watchFreezes has the main loop's long pauses noted. It is called from the main loop.
func watchFreezes() {
	r, w, err := os.Pipe()
	if err != nil {
		slog.Warn("freezes will not be noted", "error", err)
		return
	}
	C.time_loop(C.gint64(inspect.Frozen.Microseconds()), C.int(w.Fd()))
	inspect.WatchFreezes(inspect.Loop{
		Busy: func() time.Duration { return time.Duration(C.busy()) * time.Microsecond },
		Ended: func() (int, time.Duration) {
			return int(C.long_count()), time.Duration(C.long_last()) * time.Microsecond
		},
		Wait: func() {
			if C.may_sleep() != 0 {
				r.Read(make([]byte, 1))
			}
		},
	})
	wakePipe = w // the garbage collector would close it
}

var wakePipe *os.File
