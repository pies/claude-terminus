package ui

import (
	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

// takeApart empties a widget that is not used again, so that its memory is freed. A widget
// with a handler that mentions one it is in is otherwise never freed: GTK keeps the inner
// one, its handler keeps the outer one, and Go's garbage collector can't see that circle.
func takeApart(w gtk.Widgetter) {
	dropControls(w)
	switch w.(type) {
	case *promptEntry, *numberedView:
	default: // one of the app's own types around a box or the like is that box here
		if plain, ok := glib.InternObject(w).Cast().(gtk.Widgetter); ok {
			w = plain
		}
	}
	switch w.(type) {
	case *gtk.Label, *gtk.PopoverMenu, *gtk.Text, *gtk.Entry, *gtk.SearchEntry:
		return // their insides are GTK's own (a selectable label's context menu): not ours to empty
	}
	if e, ok := w.(*gtk.Expander); ok { // it has a box of its own, which it empties itself
		for _, c := range []gtk.Widgetter{e.Child(), e.LabelWidget()} {
			if c != nil {
				takeApart(c)
			}
		}
		e.SetChild(nil)
		e.SetLabelWidget(nil)
		return
	}
	for c := gtk.BaseWidget(w).FirstChild(); c != nil; c = gtk.BaseWidget(c).NextSibling() {
		takeApart(c)
	}
	switch w := w.(type) {
	case *gtk.Picture: // a big one is not left to Go's garbage collector, which sees only its handle
		delete(shownPictures, glib.InternObject(w).Native())
		w.SetPaintable(nil)
	case *gtk.MenuButton: // its popover's handlers mention what it is about
		if pop := w.Popover(); pop != nil {
			takeApart(pop)
		}
		w.SetPopover(nil)
		w.SetCreatePopupFunc(nil)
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
	case *gtk.ScrolledWindow: // its adjustments' handlers keep it too
		w.SetChild(nil)
		w.SetVAdjustment(nil)
		w.SetHAdjustment(nil)
	case *promptEntry:
		w.SetBuffer(gtk.NewTextBuffer(nil))
		dispose(w)
	case *numberedView:
		w.SetBuffer(gtk.NewTextBuffer(nil))
		dispose(w)
	case *gtk.TextView: // as do its buffer's
		w.SetBuffer(gtk.NewTextBuffer(nil))
	case interface{ SetChild(gtk.Widgetter) }: // rows, buttons, scrolled windows
		w.SetChild(nil)
	}
}

const ours = "ct" // the name of the app's own controllers; GTK's in the same widget are its own

// control adds a controller to a widget. Its handler often mentions the widget, or one that the
// widget is in: the circle again, so takeApart takes it off.
func control(w gtk.Widgetter, c gtk.EventControllerer) {
	gtk.BaseEventController(c).SetName(ours)
	gtk.BaseWidget(w).AddController(c)
}

func dropControls(w gtk.Widgetter) {
	list := gtk.BaseWidget(w).ObserveControllers()
	var mine []gtk.EventControllerer
	for i := uint(0); i < list.NItems(); i++ {
		if c, ok := list.Item(i).Cast().(gtk.EventControllerer); ok && gtk.BaseEventController(c).Name() == ours {
			mine = append(mine, c)
		}
	}
	for _, c := range mine {
		gtk.BaseWidget(w).RemoveController(c)
	}
}
