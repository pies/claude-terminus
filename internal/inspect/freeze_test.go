package inspect

import (
	"strings"
	"testing"
	"time"
)

func TestInApp(t *testing.T) {
	const head = "goroutine 40 [running]:\nclaude-terminus/internal/inspect.stacks()\n\t/x/freeze.go:80 +0x1\n\n"
	const run = "github.com/diamondburned/gotk4/pkg/gio/v2._Cfunc_g_application_run(0x1, 0x2)\n\t_cgo_gotypes.go:1 +0x4\nmain.main()\n\t/x/main.go:60 +0x5\n"
	for _, c := range []struct{ stacks, want string }{
		{head + "goroutine 1 [syscall, locked to thread]:\n" + run, "GTK's own work, such as layout and drawing"},
		{head + "goroutine 1 [syscall, locked to thread]:\ngithub.com/diamondburned/gotk4/pkg/gtk/v4._Cfunc_gtk_box_append(0x1)\n\t_cgo_gotypes.go:1\n" +
			"claude-terminus/internal/ui.(*Conversation).add(0xc0, {0x1, 0x2})\n\t/x/conversation.go:6\n" +
			"claude-terminus/internal/ui.idle.func1()\n\t/x/bugs.go:9\n" + run + "\ngoroutine 2 [select]:\nclaude-terminus/internal/ui.other()\n",
			"gtk_box_append < ui.(*Conversation).add < ui.idle.func1"},
		{"goroutine 7 [select]:\nx()\n", "(unknown)"},
	} {
		if got := inApp(c.stacks); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}

func TestFreezes(t *testing.T) {
	var l freezeList
	if l.String() != "Freezes  none\n" {
		t.Error(l.String())
	}
	for i := range 12 {
		l.add(freeze{time.Now(), time.Duration(300+i) * time.Millisecond, "x"})
	}
	if n, longest := l.count(); n != 12 || longest != 310*time.Millisecond || len(l.last) != 10 {
		t.Error(n, longest, len(l.last))
	}
}

func TestFrames(t *testing.T) {
	got := frames(`[New LWP 12]
#0  __GI___poll (fds=<optimized out>, timeout=<optimized out>) at ../sysdeps/unix/sysv/linux/poll.c:29
#1  0x00007732ef9de28d in ??? () at /usr/lib/x86_64-linux-gnu/libglib-2.0.so.0
#2  0x00007732efbbfacd in g_application_run () at /usr/lib/x86_64-linux-gnu/libgio-2.0.so.0
#3  0x0000000000fa98f2 in _cgo_x (v=0x21cd5dbbdce0) at /tmp/go-build/cgo-gcc-prolog:12349
`)
	var names []string
	for _, f := range got {
		names = append(names, strings.Join(strings.Fields(f), " "))
	}
	if want := "__GI___poll poll.c:29|? libglib-2.0.so.0|g_application_run libgio-2.0.so.0"; strings.Join(names, "|") != want {
		t.Errorf("got %q", names)
	}
}
