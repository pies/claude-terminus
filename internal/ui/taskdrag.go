package ui

import (
	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"claude-terminus/internal/todo"
)

// A task of the To Do list, with its subtasks, or a theme, with its tasks, can be dragged onto
// a tab: its session gets the message a double click starts a new one with.

type taskDrag struct {
	from  *todoView
	it    *todo.Item
	theme string
}

// dragTask lets a row (or a theme's heading) be dragged to a tab.
func (v *todoView) dragTask(w gtk.Widgetter, it *todo.Item, theme string) {
	d := gtk.NewDragSource()
	d.SetActions(gdk.ActionCopy)
	d.ConnectPrepare(func(x, y float64) *gdk.ContentProvider {
		return gdk.NewContentProviderForValue(glib.NewValue("task:" + it.ID))
	})
	d.ConnectDragBegin(func(gdk.Dragger) {
		v.app.dragged = &taskDrag{v, it, theme}
		d.SetIcon(gtk.NewWidgetPaintable(w).CurrentImage(), 0, 0)
	})
	d.ConnectDragEnd(func(gdk.Dragger, bool) { v.app.dragged = nil })
	gtk.BaseWidget(w).AddController(d)
}

// takeTasks lets the tab bar of a pane take a dragged task, on a tab.
func (p *pane) takeTasks() {
	a := p.win.app
	p.bar.SetupExtraDropTarget(gdk.ActionCopy, []glib.Type{glib.TypeString})
	p.bar.ConnectExtraDragValue(func(page *adw.TabPage, _ *glib.Value) gdk.DragAction {
		if a.dragged == nil || page == nil {
			return 0
		}
		if _, ok := a.tab(page).(*Conversation); !ok {
			return 0
		}
		return gdk.ActionCopy
	})
	p.bar.ConnectExtraDragDrop(func(page *adw.TabPage, _ *glib.Value) bool {
		t := a.dragged
		c, ok := a.tab(page).(*Conversation)
		if t == nil || !ok || c.closed {
			return false
		}
		ask := "What should I do next?"
		if t.theme == "" && t.it.Depth == 0 && len(t.it.Children) > 0 { // a theme, as a double click on its heading
			ask = "What should I do first?"
		}
		text := t.from.brief(t.it, t.theme) + "\n\n" + ask
		if t.it.ID != "" {
			t.from.list.LinkSession(t.it.ID, c.S.ID)
		}
		if c.S.Out != nil {
			c.send(text)
		} else { // not started yet: it goes once it is
			c.first = text
			c.entry.set(text, true)
		}
		a.focus(c)
		return true
	})
}
