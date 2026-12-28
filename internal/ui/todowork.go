package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/todo"
)

// Working on a task: the message a session for it starts with, the composer for one, and where
// it opens.

// isTheme is whether an item, under theme ("" for none), is a theme or a group: its tasks are the work.
func isTheme(it *todo.Item, theme string) bool {
	return theme == "" && it.Depth == 0 && len(it.Children) > 0 || it.Group()
}

// workText is what a session for a task (or a theme) starts with: its brief, and a question.
func (v *todoView) workText(it *todo.Item, theme string) string {
	ask := "What should I do next?"
	if isTheme(it, theme) {
		ask = "What should I do first?"
	}
	return v.brief(it, theme) + "\n\n" + ask
}

// brief is what a session started for a task is told.
func (v *todoView) brief(it *todo.Item, theme string) string {
	var out []string
	var subs func(it *todo.Item, depth int)
	subs = func(it *todo.Item, depth int) {
		for _, c := range it.Children {
			line := strings.Repeat("  ", depth) + "- " + c.Text + idOf(c)
			if c.Done {
				line += " (done)"
			}
			out = append(out, line)
			subs(c, depth+1)
		}
	}
	// All of them, also those that aren't shown.
	var find func(items []*todo.Item) *todo.Item
	find = func(items []*todo.Item) *todo.Item {
		for _, i := range items {
			if i.Line == it.Line && i.Text == it.Text {
				return i
			}
			if f := find(i.Children); f != nil {
				return f
			}
		}
		return nil
	}
	if whole := find(todo.Parse(v.list.Text())); whole != nil {
		it = whole
	}
	whole := isTheme(it, theme) // with all its tasks
	switch {
	case whole:
		out = append(out, "Work on the tasks of the theme"+idOf(it)+" from my to-do list: "+strings.TrimSuffix(it.Text, ":"), "Its tasks:")
		subs(it, 0)
	default:
		out = append(out, "Work on the task"+idOf(it)+" from my to-do list: "+it.Text)
		if theme != "" {
			out = append(out, "It is under: "+theme)
		}
		if len(it.Children) > 0 {
			out = append(out, "Its subitems:")
			subs(it, 0)
		}
	}
	if why, at := v.list.NotDoneWhy(it); why != "" {
		out = append(out, "A check on "+at.Format("2 Jan")+" found it not done yet: "+why)
	}
	text := it.Text
	if whole {
		var all []string // the Jira tasks of all of them
		var walk func([]*todo.Item)
		walk = func(items []*todo.Item) {
			for _, c := range items {
				all = append(all, c.Text)
				walk(c.Children)
			}
		}
		walk([]*todo.Item{it})
		text = strings.Join(all, "\n")
	}
	for _, key := range slices.Compact(slices.Sorted(slices.Values(todo.Key.FindAllString(text, -1)))) {
		if i := v.issue(key); i != nil {
			out = append(out, fmt.Sprintf("Jira %s: %s (%s)", key, i.Summary, i.URL))
		}
	}
	return strings.Join(out, "\n")
}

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
