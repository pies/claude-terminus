package ui

/*
#cgo pkg-config: gtk4
#include <gtk/gtk.h>

extern void terminusReleased(guintptr);
extern void terminusForget(guintptr);

static void forget(gpointer data, GClosure *closure) { terminusForget((guintptr) data); }

static gboolean on_event(GtkEventController *c, GdkEvent *e, gpointer data) {
	if (gdk_event_get_event_type(e) == GDK_BUTTON_RELEASE) terminusReleased((guintptr) data);
	return FALSE;
}

static void watch_release(guintptr widget, guintptr handle) {
	GtkEventController *c = gtk_event_controller_legacy_new();
	gtk_event_controller_set_propagation_phase(c, GTK_PHASE_CAPTURE);
	g_signal_connect_data(c, "event", G_CALLBACK(on_event), (gpointer) handle, forget, 0);
	gtk_event_controller_set_name(c, "ct"); // ours, for takeApart
	gtk_widget_add_controller(GTK_WIDGET((gpointer) widget), c);
}

static void dispose(guintptr object) { g_object_run_dispose(G_OBJECT((gpointer) object)); }

static void remember(guintptr object, gulong id) {
	g_object_set_data(G_OBJECT((gpointer) object), "ct-notify", (gpointer) id);
}

static void drop_handlers(guintptr object) {
	static const char *signals[] = {"clicked", "activated", "apply", "entry-activated", "changed", "map", "closed", "response", "query-tooltip"};
	GObject *o = G_OBJECT((gpointer) object);
	gulong id = (gulong) g_object_get_data(o, "ct-notify");
	if (id != 0) {
		g_signal_handler_disconnect(o, id);
		g_object_set_data(o, "ct-notify", NULL);
	}
	for (guint i = 0; i < G_N_ELEMENTS(signals); i++) {
		guint signal = g_signal_lookup(signals[i], G_OBJECT_TYPE(o));
		if (signal != 0) g_signal_handlers_disconnect_matched(o, G_SIGNAL_MATCH_ID, signal, 0, NULL, NULL, NULL);
	}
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

// terminusForget: the controller is gone. Until then its handle keeps what f mentions.
//
//export terminusForget
func terminusForget(handle C.guintptr) { cgo.Handle(handle).Delete() }

// dispose takes the handlers off a widget of a type of our own, that is not used again: the
// bindings keep those widgets forever, and with them all that their handlers mention.
func dispose(w gtk.Widgetter) { C.dispose(C.guintptr(glib.InternObject(w).Native())) }

// onProperty is NotifyProperty, once for a widget, so that letGo can undo it.
func onProperty(w gtk.Widgetter, name string, f func()) {
	id := gtk.BaseWidget(w).NotifyProperty(name, f)
	C.remember(C.guintptr(glib.InternObject(w).Native()), C.gulong(id))
}

// dropHandlers takes the app's handlers off: the usual signals of what can be clicked and typed in,
// and onProperty's. GTK keeps track of its own for other signals, and complains when they are gone.
func dropHandlers(w gtk.Widgetter) { C.drop_handlers(C.guintptr(glib.InternObject(w).Native())) }

// onRelease calls f when a mouse button goes up over a widget or what is in it, also when a
// text in it takes the click. (In C: the bindings take raw events for GObjects, which they
// are not.) The returned function ends it; the widget must not be used after.
func onRelease(w gtk.Widgetter, f func()) (end func()) {
	h := cgo.NewHandle(func() {
		if f != nil {
			f()
		}
	})
	C.watch_release(C.guintptr(glib.InternObject(w).Native()), C.guintptr(h))
	return func() { f = nil }
}
