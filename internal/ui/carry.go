package ui

import (
	"math"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

// libadwaita drags tabs, also to another window, but never the only one of a tab bar. That is
// done here. What is dragged is the tab view, which nothing else takes.

// carry lets the pane's only tab be dragged.
func (p *pane) carry() {
	a := p.win.app
	source := gtk.NewDragSource()
	source.SetActions(gdk.ActionMove)
	source.SetPropagationPhase(gtk.PhaseCapture)
	// GTK starts no drag in the first 100 ms. Until then the tab bar would take the movement,
	// to change the order of its one tab.
	var x0, y0 float64
	source.ConnectBegin(func(seq *gdk.EventSequence) { x0, y0, _ = source.Point(seq) })
	source.ConnectUpdate(func(seq *gdk.EventSequence) {
		x, y, ok := source.Point(seq)
		if ok && p.view.NPages() == 1 && x0 <= p.tabsWidth() && math.Hypot(x-x0, y-y0) > 6 {
			source.SetState(gtk.EventSequenceClaimed)
		}
	})
	source.ConnectPrepare(func(x, _ float64) *gdk.ContentProvider {
		if p.view.NPages() != 1 || x > p.tabsWidth() {
			return nil
		}
		v := glib.InitValue(adw.GTypeTabView) // (NewValue makes it a plain GObject, which no target takes)
		v.SetObject(glib.InternObject(p.view))
		return gdk.NewContentProviderForValue(v)
	})
	source.ConnectDragBegin(func(gdk.Dragger) {
		a.carried, a.landed = p, nil
		if tab := find(p.bar, "AdwTab"); tab != nil {
			source.SetIcon(gtk.NewWidgetPaintable(tab).CurrentImage(), 20, 16)
		}
	})
	source.ConnectDragCancel(func(_ gdk.Dragger, why gdk.DragCancelReason) bool {
		// Dropped on nothing: it gets a window of its own, if it hasn't one.
		if why != gdk.DragCancelUserCancelled && len(p.win.layout.panes()) > 1 {
			a.landed = func() {
				n := a.newWindow()
				p.give(n.firstPane(), 0)
				n.Present()
			}
		}
		return false
	})
	source.ConnectDragEnd(func(gdk.Dragger, bool) {
		f := a.landed
		a.carried, a.landed = nil, nil
		if f != nil { // the pane goes away with its tab, and may not while it is in use here
			idle(f)
		}
	})
	p.bar.AddController(source)
}

// takeTab makes over a place for a dragged only tab. into is asked for the pane when one
// is dropped there.
func (w *Window) takeTab(over gtk.Widgetter, into func() *pane) {
	a := w.app
	drop := gtk.NewDropTarget(adw.GTypeTabView, gdk.ActionMove)
	drop.ConnectAccept(func(gdk.Dropper) bool {
		// (The bindings' handler replaces GTK's own check of the type.)
		return a.carried != nil && glib.InternObject(a.carried).Native() != glib.InternObject(over).Native()
	})
	drop.ConnectDrop(func(_ *glib.Value, x, y float64) bool {
		from := a.carried
		if from == nil {
			return false
		}
		a.landed = func() {
			if from.gone || from.view.NPages() != 1 || w.closing {
				return
			}
			to := into()
			if to.gone {
				return
			}
			at := to.view.NPages()
			if y < float64(to.bar.Height()) && at > 0 {
				at = min(at, int(math.Round(x/to.tabsWidth()*float64(at))))
			}
			from.give(to, at)
		}
		return true
	})
	gtk.BaseWidget(over).AddController(drop)
}

// give moves the only tab to another pane.
func (p *pane) give(to *pane, at int) {
	if page := p.view.SelectedPage(); page != nil {
		p.view.TransferPage(page, to.view, at)
		to.view.SetSelectedPage(page)
		to.win.activate(to)
		to.focus()
	}
}

// droppedOn says where a tab that libadwaita drags was dropped, if not on a tab bar. The
// pane is made later: a change to the widgets now would end the drop.
func (a *App) droppedOn(into func() *pane) {
	a.dropOn = into
	after(1000, func() bool { a.dropOn = nil; return false })
}

// tabsWidth is the tab bar's without the buttons at its end.
func (p *pane) tabsWidth() float64 {
	return float64(max(1, p.bar.Width()-gtk.BaseWidget(p.bar.EndActionWidget()).Width()))
}

// find is the first widget of a type in w.
func find(w gtk.Widgetter, name string) gtk.Widgetter {
	for c := gtk.BaseWidget(w).FirstChild(); c != nil; c = gtk.BaseWidget(c).NextSibling() {
		if gtk.BaseWidget(c).TypeFromInstance().Name() == name {
			return c
		}
		if f := find(c, name); f != nil {
			return f
		}
	}
	return nil
}
