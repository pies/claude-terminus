package ui

import (
	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

// Tabs are dragged within their bar, to other panes and windows, or out of them for a window of
// their own. They stay where they are until they are dropped.

// tabDrag is what is being dragged: a tab, or a group with its tabs.
type tabDrag struct {
	from  *pane
	pages []*adw.TabPage
	group *tabGroup // nil: a tab
}

// takeTab makes over, which is not a tab bar, a place for dragged tabs. into is asked for the
// pane when some are dropped there.
func (w *Window) takeTab(over gtk.Widgetter, into func() *pane) {
	a := w.app
	drop := gtk.NewDropTarget(adw.GTypeTabView, gdk.ActionMove)
	// (The bindings' handler replaces GTK's own check of the type.)
	drop.ConnectAccept(func(gdk.Dropper) bool { return a.carried != nil })
	drop.ConnectDrop(func(*glib.Value, float64, float64) bool {
		d := a.carried
		if d == nil {
			return false
		}
		a.landed = func() {
			if w.closing {
				return
			}
			if to := into(); to != d.from {
				d.land(to, to.view.NPages(), nil)
			}
		}
		return true
	})
	control(over, drop)
}

// land puts the tabs before the one with this index, in this group. A whole group stays one.
func (d *tabDrag) land(to *pane, index int, into *tabGroup) {
	a := to.win.app
	if d.from.gone || to.gone || to.win.closing {
		return
	}
	var before *adw.TabPage // the tab they come before; it stays the same while they move
	for i := index; i < to.view.NPages() && before == nil; i++ {
		if page := to.view.NthPage(i); !d.has(page) {
			before = page
		}
	}
	for _, page := range d.pages {
		t := a.tab(page)
		if t == nil || t.in() != d.from { // closed meanwhile
			continue
		}
		if d.group == nil {
			t.setGroup(into)
		}
		at := to.view.NPages()
		if before != nil {
			at = to.view.PagePosition(before)
		}
		if to != d.from {
			d.from.view.TransferPage(page, to.view, at)
			continue
		}
		if at > to.view.PagePosition(page) {
			at--
		}
		to.view.ReorderPage(page, at)
	}
	if to != d.from && a.tab(d.pages[0]) != nil && a.tab(d.pages[0]).in() == to {
		to.view.SetSelectedPage(d.pages[0])
		to.win.activate(to)
		to.focus()
	}
	d.from.bar.later()
	to.bar.later()
	a.Save()
}

func (d *tabDrag) has(page *adw.TabPage) bool {
	for _, p := range d.pages {
		if glib.InternObject(p).Native() == glib.InternObject(page).Native() {
			return true
		}
	}
	return false
}
