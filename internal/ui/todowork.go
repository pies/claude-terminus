package ui

import (
	"cmp"
	"strings"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"terminus/internal/claude"
	"terminus/internal/todo"
)

// Working on a task: the message a session for it starts with, the composer for one, and where
// it opens.

// draft is a field whose text stays when the list is drawn again.
func (v *todoView) draft(key, hint string, css string, f func(text string)) *gtk.Entry {
	e := gtk.NewEntry()
	e.SetPlaceholderText(hint)
	e.SetText(v.drafts[key])
	e.AddCSSClass(css)
	e.ConnectChanged(func() { v.drafts[key] = e.Text() })
	e.ConnectActivate(func() { f(strings.TrimSpace(e.Text())) })
	return e
}

func (v *todoView) composerBox(it *todo.Item, full, brief string, margin int) *gtk.Box {
	start := func(details string) {
		delete(v.drafts, full)
		v.composing = ""
		if details != "" {
			brief += "\n\n" + details
		}
		v.app.startWork(v, it, brief+"\n\nWhat should I do next?", true)
		v.redraw()
	}
	v.composer = v.draft(full, "Add details for the session (optional)", "todo-details", start)
	v.composer.SetHExpand(true)
	v.composer.SetWidthChars(10)
	v.composer.SetTooltipText(brief)
	keys := gtk.NewEventControllerKey()
	keys.ConnectKeyPressed(func(key, _ uint, _ gdk.ModifierType) bool {
		if key == gdk.KEY_Escape {
			v.composing = ""
			v.redraw()
			return true
		}
		return false
	})
	control(v.composer, keys)
	entry := v.composer
	b := gtk.NewButtonWithLabel("Start Session")
	b.SetCSSClasses([]string{"pill", "todo-run"})
	b.SetVAlign(gtk.AlignCenter)
	b.ConnectClicked(func() { start(strings.TrimSpace(entry.Text())) })
	box := hbox(8)
	box.SetMarginStart(margin + 24)
	box.SetMarginTop(4)
	box.SetMarginBottom(8)
	box.Append(v.composer)
	box.Append(b)
	return box
}

// startWork opens a session that works on a task (or a theme), in the window of the list's
// project. The task keeps it: unless fresh, its session goes on if it has one.
func (a *App) startWork(from *todoView, it *todo.Item, text string, fresh bool) {
	w := a.workWindow(from.list)
	if w == nil {
		w = from.win
	}
	if w == nil {
		return
	}
	w.Present()
	place := workPlace(from, w)
	if id := from.list.SessionOf(it.ID); id != "" && !fresh {
		if c := a.session(id); c != nil {
			a.focus(c)
			return
		}
		if path := claude.FindTranscript(id); path != "" {
			if i, err := claude.ReadInfo(path); err == nil && claude.IsDir(i.Cwd) {
				w.openSession(i, w.Account(), "", func(c *Conversation) {
					c.todoList = from.list.Target
					place(c)
				})
				return
			}
		}
	}
	start := func() {
		c := NewConversation(newID(), cmp.Or(from.list.Folder, w.projectFolder(), claude.Home), w.Account(), "", false)
		c.todoList = from.list.Target
		from.list.LinkSession(it.ID, c.S.ID) // (its task bar looks when the tab shows)
		c.first = text
		c.entry.set(text, true)
		place(c)
	}
	if id := from.list.SessionOf(it.ID); id != "" && !fresh && len(a.computers) > 0 {
		w.findThere(id, place, start)
		return
	}
	start()
}

// workPlace puts a task's session in the pane used last.
func workPlace(from *todoView, w *Window) placer { return w.inTab }
