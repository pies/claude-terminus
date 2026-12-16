package ui

import "github.com/diamondburned/gotk4/pkg/gtk/v4"

// takeApart empties a widget that is not used again, so that its memory is freed. A widget
// with a handler that mentions one it is in is otherwise never freed: GTK keeps the inner
// one, its handler keeps the outer one, and Go's garbage collector can't see that circle.
func takeApart(w gtk.Widgetter) {
	switch w.(type) {
	case *gtk.Label, *gtk.Popover, *gtk.PopoverMenu, *gtk.Text, *gtk.Entry, *gtk.SearchEntry:
		return // their insides are GTK's own (a selectable label's context menu): not ours to empty
	}
	for c := gtk.BaseWidget(w).FirstChild(); c != nil; c = gtk.BaseWidget(c).NextSibling() {
		takeApart(c)
	}
	switch w := w.(type) {
	case *gtk.Box:
		clearBox(w)
	case *gtk.ListBox:
		w.RemoveAll()
	case *gtk.Grid:
		for c := w.FirstChild(); c != nil; c = w.FirstChild() {
			w.Remove(c)
		}
	case *gtk.Overlay:
		w.SetChild(nil)
	case interface{ SetChild(gtk.Widgetter) }: // rows, buttons, scrolled windows
		w.SetChild(nil)
	}
}
