package ui

import (
	"time"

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

var unused []gtk.Widgetter // to take apart

// takeApartLater does it a little at a time, once what was asked for is on the screen: a list
// of 70 tasks takes a tenth of a second. The widgets have to be out of the window already.
func takeApartLater(ws ...gtk.Widgetter) {
	start := len(unused) == 0
	unused = append(unused, ws...)
	if !start || len(ws) == 0 {
		return
	}
	after(30, func() bool {
		for end := time.Now().Add(5 * time.Millisecond); len(unused) > 0 && time.Now().Before(end); {
			w := unused[0]
			unused[0] = nil
			unused = unused[1:]
			if b, ok := w.(*gtk.Box); ok { // its parts, one by one
				var parts []gtk.Widgetter
				for c := b.FirstChild(); c != nil; c = b.FirstChild() {
					b.Remove(c)
					parts = append(parts, c)
				}
				unused = append(parts, unused...)
			}
			takeApart(w)
		}
		if len(unused) == 0 {
			unused = nil
			return false
		}
		return true
	})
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

// letGo is for a closed dialog of libadwaita, whose rows can't be emptied: it takes the app's
// handlers off all that is in it. Nothing keeps it then.
func letGo(w gtk.Widgetter) {
	dropControls(w)
	for c := gtk.BaseWidget(w).FirstChild(); c != nil; c = gtk.BaseWidget(c).NextSibling() {
		letGo(c)
	}
	dropHandlers(w)
}
