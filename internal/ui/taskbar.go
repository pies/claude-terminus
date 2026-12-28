package ui

import (
	"slices"
	"strings"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"claude-terminus/internal/markdown"
	"claude-terminus/internal/todo"
)

// The session of a To Do task shows it at its top: a tick for done, what it is, and a button
// that shows it in the list.

type taskBar struct {
	*gtk.Box
	c       *Conversation
	tick    *gtk.CheckButton
	text    *gtk.Label
	show    *gtk.Button
	list    *todo.Compiler
	id      string
	setting bool // the app sets the tick, not the user
}

func newTaskBar(c *Conversation) *taskBar {
	b := &taskBar{Box: hbox(8, "task-bar"), c: c, tick: gtk.NewCheckButton(), text: label("")}
	b.tick.SetVAlign(gtk.AlignCenter)
	b.tick.SetFocusOnClick(false)
	b.tick.ConnectToggled(func() {
		if !b.setting {
			idle(b.toggle)
		}
	})
	b.show = iconButton("checkbox-checked-symbolic", "Show it in To Do", func() { c.pane.win.revealTask(b.list, b.id) })
	b.show.SetFocusOnClick(false)
	b.text.SetEllipsize(pango.EllipsizeEnd)
	b.text.SetHExpand(true)
	b.Append(b.tick)
	b.Append(b.text)
	b.Append(b.show)
	b.SetVisible(false)
	return b
}

// taskList is the list that has the session's task; nil: it works on none.
func (c *Conversation) taskList() *todo.Compiler {
	if theApp == nil {
		return nil
	}
	lists := []*todo.Compiler{theApp.todos[c.todoList]}
	if c.pane != nil {
		lists = append(lists, c.pane.win.todoList()) // also when its To Do wasn't opened yet
	}
	for _, t := range theApp.todos {
		lists = append(lists, t)
	}
	for _, t := range lists {
		if t != nil && theApp.listComputer(t) == c.computer && t.TaskOf(c.S.ID) != "" {
			return t
		}
	}
	return nil
}

// showTaskBars shows the tasks of a list as they are now in the sessions in sight. (Others
// look when they come into sight.)
func (a *App) showTaskBars(list *todo.Compiler) {
	for c := range a.conversations() {
		if c.Mapped() && (c.task.list == nil || c.task.list == list) {
			c.task.update()
		}
	}
}

func (b *taskBar) update() {
	b.list, b.id = nil, ""
	if b.c.closed || b.c.pane == nil {
		return
	}
	var at place
	if t := b.c.taskList(); t != nil {
		b.id = t.TaskOf(b.c.S.ID)
		at = findPlaceOf(todo.Parse(t.Text()), b.id)
		b.list = t
	}
	b.SetVisible(at.it != nil)
	if at.it == nil { // no task, or it is no longer in the list
		return
	}
	theme, title, details := at.texts()
	// The title first: a narrow pane cuts off the rest.
	text, tip := "<b>"+markdown.Escape(title)+"</b>", title
	for _, t := range []string{theme, details} {
		if t != "" {
			text += `<span alpha="55%">   ` + markdown.Escape(t) + "</span>"
			tip += "\n" + t
		}
	}
	b.text.SetMarkup(text)
	b.text.SetTooltipText(tip)
	b.setting = true
	b.tick.SetActive(at.it.Done)
	b.setting = false
	b.tick.SetVisible(!isTheme(at.it, at.path)) // a theme is done when its tasks are
	b.tick.SetTooltipText("Done")
	if at.it.Done {
		b.tick.SetTooltipText("Not done after all")
	}
	setClass(b, "done", at.it.Done)
	w := b.c.pane.win
	b.show.SetVisible(!(at.it.Done && b.list.State.HideDone) && (w.todoList() == b.list || w.app.listWindow(b.list) != nil))
}

func (b *taskBar) toggle() {
	if b.list == nil {
		return
	}
	if at := findPlaceOf(todo.Parse(b.list.Text()), b.id); at.it != nil {
		b.list.Toggle(at.it, at.path)
	}
	b.update()
}

// place is an item and where it is: the path of what it is in, as the list's rows have it
// ("Shop: Launch"), and those items, from the theme down.
type place struct {
	it   *todo.Item
	path string
	in   []*todo.Item
}

func findPlaceOf(items []*todo.Item, id string) place {
	if id == "" {
		return place{}
	}
	var find func(items []*todo.Item, in place) place
	find = func(items []*todo.Item, in place) place {
		for _, it := range items {
			if it.ID == id {
				in.it = it
				return in
			}
			name := it.Text
			if holdsTasks(it) {
				name = it.Name()
			}
			if in.path != "" {
				name = in.path + ": " + name
			}
			if f := find(it.Children, place{path: name, in: append(slices.Clone(in.in), it)}); f.it != nil {
				return f
			}
		}
		return place{}
	}
	return find(items, place{})
}

// texts is what the bar says of the item: what it is in, its title, and its details without
// the links.
func (p place) texts() (theme, title, details string) {
	var in []string
	for _, i := range p.in {
		in = append(in, i.Name())
	}
	theme = strings.Join(in, " › ")
	if isTheme(p.it, p.path) {
		return theme, p.it.Name(), plural(p.it.OpenTasks(), "open task")
	}
	title, details = todo.Split(p.it.Text)
	if t := bare(title); t != "" {
		title = t
	}
	return theme, title, bare(details)
}

// unfold takes what the item is in out of the folded ones.
func (p place) unfold(collapsed []string) []string {
	return slices.DeleteFunc(slices.Clone(collapsed), func(key string) bool {
		return slices.ContainsFunc(p.in, func(i *todo.Item) bool {
			return key == "^"+i.ID || i.Depth == 0 && key == i.Name()
		})
	})
}

// revealTask opens To Do at a task, in this window if it has that list.
func (w *Window) revealTask(list *todo.Compiler, id string) {
	if list == nil {
		return
	}
	if f := w.app.farList(list); f != nil && f.on != nil {
		if w.todoList() != list {
			w.showListOf(w.app.listKey(list))
		}
	} else if w.todoList() != list {
		if w = w.app.listWindow(list); w == nil {
			return
		}
		w.Present()
	}
	w.showTodo(false)
	if w.todo != nil {
		w.todo.reveal(id)
	}
}

// listWindow is a window that shows a list: the one of its work, else any.
func (a *App) listWindow(t *todo.Compiler) *Window {
	if w := a.workWindow(t); w != nil {
		return w
	}
	for _, w := range a.windows {
		if !w.closing && w.todoList() == t {
			return w
		}
	}
	return nil
}

// reveal scrolls to a task, out of what hides it, and lights it up for a moment.
func (v *todoView) reveal(id string) {
	wait := uint(1)
	if v.searching() {
		v.search.SetText("")
		wait = 300 // the search tells of it a little later, and goes to the top
	}
	after(wait, func() bool {
		s := &v.list.State
		if open := findPlaceOf(todo.Parse(v.list.Text()), id).unfold(s.Collapsed); len(open) != len(s.Collapsed) {
			s.Collapsed = open
			v.list.SaveView()
		}
		v.seek, v.seekRow, v.shown = id, nil, ""
		v.render()
		v.seek = ""
		if row := v.seekRow; row != nil {
			v.seekRow = nil
			gtk.BaseWidget(row).AddCSSClass("todo-found")
			after(1500, func() bool { gtk.BaseWidget(row).RemoveCSSClass("todo-found"); return false })
		}
		return false
	})
}
