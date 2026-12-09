package ui

/*
#cgo pkg-config: gtk4
#include <gtk/gtk.h>

static void hinted_text(void) {
	GtkSettings *s = gtk_settings_get_default();
	if (s && g_object_class_find_property(G_OBJECT_GET_CLASS(s), "gtk-font-rendering"))
		g_object_set(s, "gtk-font-rendering", GTK_FONT_RENDERING_MANUAL, NULL);
}
*/
import "C"

// hintedText draws text as the desktop's font settings say (hinting included), not as GTK 4
// does by itself: unhinted, where thin strokes fall between pixels. A "=" then looks like a
// dash at small sizes.
func hintedText() { C.hinted_text() }
