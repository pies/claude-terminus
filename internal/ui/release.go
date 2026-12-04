package ui

/*
#cgo pkg-config: gtk4
#include <gtk/gtk.h>

extern void terminusReleased(guintptr);

static gboolean on_event(GtkEventController *c, GdkEvent *e, gpointer data) {
	if (gdk_event_get_event_type(e) == GDK_BUTTON_RELEASE) terminusReleased((guintptr) data);
	return FALSE;
}

static void watch_release(guintptr widget, guintptr handle) {
	GtkEventController *c = gtk_event_controller_legacy_new();
	gtk_event_controller_set_propagation_phase(c, GTK_PHASE_CAPTURE);
	g_signal_connect(c, "event", G_CALLBACK(on_event), (gpointer) handle);
	gtk_widget_add_controller(GTK_WIDGET((gpointer) widget), c);
}
*/
import "C"

import (
	"runtime/cgo"

	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

//export terminusReleased
func terminusReleased(handle C.guintptr) { cgo.Handle(handle).Value().(func())() }

// onRelease calls f when a mouse button goes up over a widget or what is in it, also when a
// text in it takes the click. (In C: the bindings take raw events for GObjects, which they
// are not.) The returned function ends it; the widget must not be used after.
func onRelease(w gtk.Widgetter, f func()) (end func()) {
	on := true
	h := cgo.NewHandle(func() {
		if on {
			f()
		}
	})
	C.watch_release(C.guintptr(glib.InternObject(w).Native()), C.guintptr(h))
	return func() { on = false }
}
