package ui

/*
#cgo pkg-config: gtk4
#include <gtk/gtk.h>

static int widgets_in(guintptr p) {
	GtkWidget *w = GTK_WIDGET((gpointer) p);
	int n = 1;
	for (GtkWidget *c = gtk_widget_get_first_child(w); c; c = gtk_widget_get_next_sibling(c)) n += widgets_in((guintptr) c);
	return n;
}
*/
import "C"

import (
	"fmt"
	"log/slog"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"claude-terminus/internal/bugs"
	"claude-terminus/internal/claude"
	"claude-terminus/internal/inspect"
)

// watchUse gives freed memory back to the system every few minutes (C's allocator keeps it
// otherwise: hundreds of megabytes after some tabs were closed), logs once an hour how much
// the app has, notes when the window freezes, and answers `terminus debug`.
func (a *App) watchUse() {
	about := inspect.App{Version: bugs.Version(), Dir: bugs.Dir(), CMemory: func() int { return cMemory() >> 20 },
		UI: func(answer func(string)) { idle(func() { answer(a.sizes()) }) }}
	if err := inspect.Serve(inspect.Socket(claude.StateHome()), about); err != nil {
		slog.Warn("terminus debug will not work", "error", err)
	}
	watchFreezes()
	go func() {
		tick := time.NewTicker(5 * time.Minute)
		for n := 1; ; n++ {
			<-tick.C
			giveBack()
			if n%12 == 0 {
				about.LogMemory()
			}
		}
	}()
}

// sizes are the tabs of each window with how much is in them.
func (a *App) sizes() string {
	var b strings.Builder
	for _, w := range a.windows {
		fmt.Fprintf(&b, "Window %q: %d widgets\n   rows  hidden  widgets\n", w.Title(), widgetsIn(w))
		for _, t := range w.tabs() {
			rows, hidden, name := "", "", t.Label()
			if c, ok := t.(*Conversation); ok {
				rows, hidden = fmt.Sprint(c.rowCount()), fmt.Sprint(max(0, c.from-1))
			} else {
				name = filepath.Base(name)
			}
			fmt.Fprintf(&b, "%7s %7s %8d  %s\n", rows, hidden, widgetsIn(t), name)
		}
	}
	return b.String()
}

// widgetsIn counts a widget and all that are in it. In C: it makes no Go objects for them.
func widgetsIn(w gtk.Widgetter) int {
	n := int(C.widgets_in(C.guintptr(glib.InternObject(w).Native())))
	runtime.KeepAlive(w)
	return n
}

func (c *Conversation) rowCount() (n int) {
	if last := c.list.LastChild(); last != nil {
		if r, ok := last.(*gtk.ListBoxRow); ok {
			n = r.Index() + 1
		}
	}
	return n
}
