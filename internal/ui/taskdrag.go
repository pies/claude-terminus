package ui

import (
	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"claude-terminus/internal/todo"
)

// A task of the To Do list, with its subtasks, or a theme, with its tasks, can be dragged onto
// a session, or its tab: that gets the message a double click starts a new one with.

type taskDrag struct {
	from  *todoView
	it    *todo.Item
	theme string
}

// dragTask lets a row (or a theme's heading) be dragged to a session.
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
	control(w, d)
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
		c, ok := a.tab(page).(*Conversation)
		return ok && c.work(a.dragged)
	})
}

// takeTasks lets a task be dropped anywhere on the conversation. frame shows over it meanwhile.
func (c *Conversation) takeTasks(over *gtk.Overlay) {
	note := label("Work on this here", "drop-note")
	note.SetHAlign(gtk.AlignCenter)
	note.SetVAlign(gtk.AlignCenter)
	note.SetHExpand(true)
	frame := hbox(0, "tool-drop-preview")
	frame.Append(note)
	frame.SetCanTarget(false)
	frame.SetVisible(false)
	over.AddOverlay(frame)
	drop := gtk.NewDropTarget(glib.TypeString, gdk.ActionCopy)
	drop.SetPropagationPhase(gtk.PhaseCapture) // before the prompt, which takes any text
	drop.ConnectAccept(func(gdk.Dropper) bool { return theApp.dragged != nil && !c.closed })
	drop.ConnectEnter(func(_, _ float64) gdk.DragAction {
		frame.SetVisible(true)
		return gdk.ActionCopy
	})
	drop.ConnectLeave(func() { frame.SetVisible(false) })
	drop.ConnectDrop(func(*glib.Value, float64, float64) bool {
		frame.SetVisible(false)
		return c.work(theApp.dragged)
	})
	control(c, drop)
	c.AddCSSClass("takes-tasks")
}

// work gives the session a dragged task.
func (c *Conversation) work(t *taskDrag) bool {
	if t == nil || c.closed {
		return false
	}
	text := t.from.workText(t.it, t.theme)
	if t.it.ID != "" && theApp.listComputer(t.from.list) == c.computer { // else the list can't tell that session
		t.from.list.LinkSession(t.it.ID, c.S.ID)
		c.todoList = theApp.listKey(t.from.list)
		c.task.update()
	}
	if c.S.Out != nil {
		c.send(text)
	} else { // not started yet: it goes once it is
		c.first = text
		c.entry.set(text, true)
	}
	theApp.focus(c)
	return true
}
