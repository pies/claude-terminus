package ui

import (
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

// To Do is a sidebar of the window, at its left or right, as wide as the user made it. The
// button in the header (and Ctrl+Shift+K, win.todo) shows it and hides it; its ⋮ menu moves it
// to the other side. Hidden, it stays: the list keeps being updated, as an open tab was.

const todoWidth = 440 // what it starts with

// newSide makes the place for the sidebar, next to main.
func (w *Window) newSide(main gtk.Widgetter) *gtk.Paned {
	w.side = gtk.NewPaned(gtk.OrientationHorizontal)
	w.todoBox = vbox(0, "todo-side")
	w.todoBox.SetVisible(false)
	w.todoBox.SetSizeRequest(280, -1)
	w.mainBox = main
	w.side.SetWideHandle(false)
	w.placeSide()
	w.side.NotifyProperty("position", func() {
		if !w.todoBox.Visible() || w.placing {
			return
		}
		width := w.side.Position() // the width it is dragged to
		if w.todoRight {
			width = w.side.Width() - w.side.Position()
		}
		if width > 0 && w.side.Width() > 0 {
			w.todoWide = width
		}
	})
	return w.side
}

// placeSide puts the sidebar at its side, at its width.
func (w *Window) placeSide() {
	w.placing = true
	defer func() { w.placing = false }()
	w.side.SetStartChild(nil)
	w.side.SetEndChild(nil)
	if w.todoRight {
		w.side.SetStartChild(w.mainBox)
		w.side.SetEndChild(w.todoBox)
		w.side.SetResizeStartChild(true)
		w.side.SetResizeEndChild(false)
		w.side.SetShrinkEndChild(false)
		w.side.SetShrinkStartChild(false)
	} else {
		w.side.SetStartChild(w.todoBox)
		w.side.SetEndChild(w.mainBox)
		w.side.SetResizeStartChild(false)
		w.side.SetResizeEndChild(true)
		w.side.SetShrinkStartChild(false)
		w.side.SetShrinkEndChild(false)
	}
	w.sizeSide()
}

// sizeSide gives the sidebar its width, once the window has one.
func (w *Window) sizeSide() {
	width := w.todoWide
	if width <= 0 {
		width = todoWidth
	}
	idle(func() {
		total := w.side.Width()
		if total <= 0 {
			after(100, func() bool { w.sizeSide(); return false })
			return
		}
		w.placing = true
		defer func() { w.placing = false }()
		width := min(width, total-320)
		if w.todoRight {
			w.side.SetPosition(total - width)
		} else {
			w.side.SetPosition(width)
		}
	})
}

// toggleTodo shows the sidebar, or hides it.
func (w *Window) toggleTodo() {
	if w.todoBox.Visible() && w.todo != nil {
		w.hideTodo()
		return
	}
	w.showTodo(true)
}

// openTodo shows the sidebar, and goes to it.
func (w *Window) openTodo() { w.showTodo(true) }

func (w *Window) showTodo(focus bool) {
	if w.todo == nil || w.todo.list != w.todoList() {
		if w.todoList() == nil {
			w.noTodoFile()
			return
		}
		w.setTodo(w.newTodoView())
	}
	if w.todo == nil {
		return
	}
	w.todoBox.SetVisible(true)
	w.todoBtn.AddCSSClass("todo-shown")
	w.feedBtn.SetVisible(true)
	w.todoBtn.RemoveCSSClass("todo-attention")
	w.sizeSide()
	if focus {
		w.todo.Focus()
	}
	w.app.Save()
}

func (w *Window) hideTodo() {
	if w.todoBox.HasFocus() || w.todoBox.StateFlags()&gtk.StateFlagFocusWithin != 0 {
		if w.active != nil {
			w.activate(w.active)
		}
	}
	w.todoBox.SetVisible(false)
	w.todoBtn.RemoveCSSClass("todo-shown")
	w.feedBtn.SetVisible(false)
	w.app.Save()
}

// toggleFeed shows the To Do sidebar's feed (what is new in the sources), or hides it.
func (w *Window) toggleFeed() {
	w.feedHidden = !w.feedHidden
	w.showFeed()
	w.app.Save()
}

func (w *Window) showFeed() {
	if w.todo != nil && w.todo.feed != nil {
		w.todo.feed.SetVisible(!w.feedHidden)
		if !w.feedHidden && w.todo.placeFeed != nil {
			w.todo.placeFeed() // at the height it had
		}
	}
	if w.feedHidden {
		w.feedBtn.RemoveCSSClass("todo-shown")
	} else {
		w.feedBtn.AddCSSClass("todo-shown")
	}
}

// setTodo puts a list's view in the sidebar, in place of the one there; nil leaves it empty.
func (w *Window) setTodo(v *todoView) {
	if old := w.todo; old != nil {
		w.todoBox.Remove(old)
		old.win = nil
	}
	w.todo = v
	if v != nil {
		v.win = w
		v.SetVExpand(true)
		w.showFeed()
		w.todoBox.Append(v)
	}
}

// todoSeen: the sidebar is in sight, in the window in use.
func (w *Window) todoSeen() bool { return w.IsActive() && w.todoBox.Visible() }

// moveTodo puts the sidebar at the other side.
func (w *Window) moveTodo() {
	w.todoRight = !w.todoRight
	w.placeSide()
	w.app.Save()
}
