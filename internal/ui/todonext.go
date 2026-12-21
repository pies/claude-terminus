package ui

import (
	"slices"
	"time"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"claude-terminus/internal/todo"
)

// The To Do list by what's next, in place of by area: the tasks of all themes together, in
// sections by what each needs. And tasks' kinds, which put them there.

const (
	sortNext = "next"
	notNow   = "notnow" // the section of the tasks put back
)

// nextSection is a part of the list by what's next.
type nextSection struct {
	key, name string
	tasks     []nextTask
}

// nextTask is a task (with its steps), and the theme and groups it is in.
type nextTask struct {
	it    *todo.Item
	place string
}

// nextSections sorts the open tasks into sections: what is urgent or someone waits for, then
// work, what to judge and test, what waits, what the user put back, and what is for later. Within
// one, the order stays, by priority.
func nextSections(items []*todo.Item, kinds map[string]string, prio map[string]int, back map[string]bool, waits func(id string) (waiting, ready bool)) []nextSection {
	out := []nextSection{{key: "first", name: "First"}, {key: "todo", name: "To do"}, {key: todo.Judge, name: "To judge"}, {key: todo.Test, name: "To test"},
		{key: todo.Waiting, name: "Waiting"}, {key: notNow, name: "Not now"}, {key: todo.Later, name: "Later"}}
	section := func(it *todo.Item) int {
		waiting, ready := waits(it.ID)
		p := prio[it.ID]
		switch kind := kinds[it.ID]; {
		case kind == todo.Later && !ready:
			return 6
		case back[it.ID]:
			return 5
		case ready, kind == todo.Reply:
			return 0
		case waiting, kind == todo.Waiting:
			return 4
		case p == 1 || p == 2:
			return 0
		case kind == todo.Judge:
			return 2
		case kind == todo.Test:
			return 3
		}
		return 1
	}
	var walk func(items []*todo.Item, place string)
	walk = func(items []*todo.Item, place string) {
		for _, it := range items {
			if holdsTasks(it) {
				name := it.Name()
				if place != "" {
					name = place + ": " + name
				}
				walk(it.Children, name)
			} else {
				s := &out[section(it)]
				s.tasks = append(s.tasks, nextTask{it, place})
			}
		}
	}
	walk(items, "")
	rank := func(t nextTask) int {
		if p := prio[t.it.ID]; p > 0 {
			return p
		}
		return 6
	}
	for i := range out {
		slices.SortStableFunc(out[i].tasks, func(a, b nextTask) int { return rank(a) - rank(b) })
	}
	return slices.DeleteFunc(out, func(s nextSection) bool { return len(s.tasks) == 0 })
}

// holdsTasks is whether an item is a theme or a group, not a task.
func holdsTasks(it *todo.Item) bool {
	return it.Group() || it.Depth == 0 && len(it.Children) > 0
}

// next is a section of the list by what's next. Not now and Later are folded until they are opened.
func (v *todoView) next(s nextSection) *gtk.Box {
	key := "next:" + s.key
	folded := slices.Contains(v.list.State.Collapsed, key) != (s.key == todo.Later || s.key == notNow) && !v.searching()
	if folded && v.seek != "" && slices.ContainsFunc(s.tasks, func(t nextTask) bool { return t.it.ID == v.seek }) {
		toggleIn(&v.list.State.Collapsed, key) // the task to show is in it
		v.later(v.list.SaveView)
		folded = false
	}
	box := vbox(0, "todo-theme")
	top, _ := v.heading(s.name, "", folded, len(s.tasks), func() {
		toggleIn(&v.list.State.Collapsed, key)
		v.later(v.list.SaveView)
	})
	box.Append(top)
	if folded {
		return box
	}
	v.section = s.key
	defer func() { v.section = "" }()
	for _, t := range s.tasks {
		v.place = t.place
		v.rows(box, t.it, t.place, 0, false)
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
	if v.section == notNow {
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
		l := wrapped(capital(bare(title)))
		b.SetChild(l)
		b.SetActive(v.keepStale[it.ID])
		keep[it.ID] = b.Active()
		b.SetTooltipText(capital(bare(details)))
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
