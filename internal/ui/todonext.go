package ui

import (
	"slices"
	"time"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"terminus/internal/todo"
)

// The To Do list by what's next, in place of by area: the tasks of all themes together, in
// sections by what each needs. And tasks' kinds, which put them there.

const (
	sortNext = "next"
)

// next is a section of the list by what's next. Not now and Later are folded until they are opened.
func (v *todoView) next(s todo.NextSection) *gtk.Box {
	key := "next:" + s.Key
	folded := slices.Contains(v.list.State.Collapsed, key) != (s.Key == todo.Later || s.Key == todo.NotNowSection) && !v.searching()
	if folded && v.seek != "" && slices.ContainsFunc(s.Tasks, func(t todo.NextTask) bool { return t.It.ID == v.seek }) {
		toggleIn(&v.list.State.Collapsed, key) // the task to show is in it
		v.later(v.list.SaveView)
		folded = false
	}
	box := vbox(0, "todo-theme")
	top, _ := v.heading(s.Name, "", folded, len(s.Tasks), func() {
		toggleIn(&v.list.State.Collapsed, key)
		v.later(v.list.SaveView)
	})
	box.Append(top)
	if folded {
		return box
	}
	v.section = s.Key
	defer func() { v.section = "" }()
	for _, t := range s.Tasks {
		v.place = t.Place
		v.rows(box, t.It, t.Place, 0, false)
		v.place = ""
	}
	return box
}

// kindChip says what kind of task it is, by area (by what's next, its section says it); nil for
// plain work.
func (v *todoView) kindChip(it *todo.Item) *gtk.Label {
	kind := v.kinds[it.ID]
	if kind == todo.ToDo || v.byNext() || it.Done {
		return nil
	}
	l := label(todo.KindName(kind), "todo-kind", "todo-kind-"+kind)
	l.SetVAlign(gtk.AlignStart)
	return l
}

// notNowButton puts a task back until tomorrow, by what's next, or takes it up again; nil where
// that is of no use.
func (v *todoView) notNowButton(it *todo.Item) *gtk.Button {
	if v.section == "" || v.section == todo.Later || it.ID == "" || it.Done {
		return nil
	}
	text, tip, on := "Not now", "Put it back until tomorrow morning: it goes to Not now, further down", true
	if v.section == todo.NotNowSection {
		text, tip, on = "Now", "Take it up again", false
	}
	b := gtk.NewButtonWithLabel(text)
	b.SetCSSClasses([]string{"flat", "todo-notnow"})
	b.SetVAlign(gtk.AlignStart)
	b.SetTooltipText(tip)
	b.ConnectClicked(func() { v.later(func() { v.list.SetNotNow(it.ID, on, time.Now()) }) })
	return b
}

func (v *todoView) byNext() bool { return sortOf(v.list.State.Sort) == sortNext }

// kindRow sets a task's kind, the one it has marked.
func (v *todoView) kindRow(it *todo.Item, done func()) *gtk.Box {
	row := hbox(2, "todo-prio-row")
	now := v.list.Kinds()[it.ID]
	tips := map[string]string{todo.ToDo: "Work to do now", todo.Reply: "Someone waits for your answer", todo.Judge: "It needs your opinion. Untouched for 14 days, it is closed as not tried",
		todo.Test:    "Only you can test it, as in your car. Untouched for 14 days, it is closed as not tried",
		todo.Waiting: "For someone, a release or a date", todo.Later: "An idea, or something for some day. It isn't counted"}
	for _, k := range todo.Kinds {
		b := gtk.NewButtonWithLabel(k.Name)
		b.AddCSSClass("flat")
		if k.Kind == now {
			b.AddCSSClass("todo-prio-now")
		}
		b.SetTooltipText(tips[k.Kind])
		b.ConnectClicked(func() {
			done()
			v.later(func() { v.list.SetKind(it.ID, k.Kind) })
		})
		row.Append(b)
	}
	return row
}

// staleCard asks which of the tasks that nothing happened to for a month to keep.
func (v *todoView) staleCard(tasks []*todo.Item) *gtk.Box {
	box := vbox(8, "todo-ask")
	box.Append(wrapped("Still want these? Nothing happened to them for a month. Tick the ones to keep.", "todo-about"))
	keep := map[string]bool{}
	drop := gtk.NewButtonWithLabel("Drop All")
	for _, it := range tasks {
		title, details := todo.Split(it.Text)
		b := gtk.NewCheckButton()
		l := wrapped(capital(todo.Bare(title)))
		b.SetChild(l)
		b.SetActive(v.keepStale[it.ID])
		keep[it.ID] = b.Active()
		b.SetTooltipText(capital(todo.Bare(details)))
		b.ConnectToggled(func() {
			keep[it.ID] = b.Active()
			v.keepStale[it.ID] = b.Active()
			drop.SetLabel(dropText(keep))
		})
		box.Append(b)
	}
	drop.SetLabel(dropText(keep))
	drop.SetCSSClasses([]string{"pill", "todo-option"})
	drop.SetTooltipText("They go to the closed tasks, where a click brings them back")
	all := gtk.NewButtonWithLabel("Keep All")
	all.SetCSSClasses([]string{"pill", "todo-option"})
	settle := func(keep map[string]bool) {
		v.keepStale = map[string]bool{}
		v.later(func() { v.list.SettleStale(tasks, keep) })
	}
	drop.ConnectClicked(func() { settle(keep) })
	all.ConnectClicked(func() {
		for _, it := range tasks {
			keep[it.ID] = true
		}
		settle(keep)
	})
	buttons := hbox(6)
	buttons.Append(all)
	buttons.Append(drop)
	box.Append(buttons)
	return box
}

func dropText(keep map[string]bool) string {
	for _, on := range keep {
		if on {
			return "Drop the Others"
		}
	}
	return "Drop All"
}
