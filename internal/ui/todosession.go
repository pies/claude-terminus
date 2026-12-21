package ui

import (
	"slices"
	"strings"
	"time"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"claude-terminus/internal/todo"
)

// The To Do sidebar lists the tasks by what's next, or by theme: sorted by name, by when items came,
// or by the themes' sizes.

var todoSorts = []struct{ sort, text, tip string }{
	{"", "Default", "The themes from A to Z, the tasks in them in the order they came"},
	{sortNext, "What's Next", "By what each task needs, not by theme: first what is urgent or someone waits for"},
	{"newest", "Newest", "The items that came last on top"},
	{"oldest", "Oldest", "The items that have been there longest on top"},
	{"smallest", "Smallest", "The themes with the fewest items on top"},
	{"biggest", "Biggest", "The themes with the most items on top"},
}

// sortOf is how the list is sorted; one no longer offered is the default.
func sortOf(s string) string {
	for _, o := range todoSorts {
		if o.sort == s {
			return s
		}
	}
	return ""
}

// sortButton chooses how the list is sorted: a dropdown that shows the order chosen.
func (v *todoView) sortButton() *gtk.DropDown {
	s := &v.list.State
	names := make([]string, len(todoSorts))
	at := 0
	for i, o := range todoSorts {
		names[i] = o.text
		if o.sort == sortOf(s.Sort) {
			at = i
		}
	}
	d := gtk.NewDropDownFromStrings(names)
	d.AddCSSClass("todo-sort")
	d.SetVAlign(gtk.AlignCenter)
	d.SetSelected(uint(at))
	tip := func() { d.SetTooltipText("Sort: " + todoSorts[d.Selected()].tip) }
	tip()
	d.NotifyProperty("selected", func() {
		if o := todoSorts[d.Selected()]; o.sort != sortOf(s.Sort) {
			s.Sort = o.sort
			tip()
			idle(v.list.SaveView)
		}
	})
	return d
}

// sorted is the list in the order chosen, a copy; what has a priority comes first, but
// among the themes in the default order.
func (v *todoView) sorted(items []*todo.Item) []*todo.Item {
	out, prio := v.ordered(items), v.list.Priorities()
	if sortOf(v.list.State.Sort) != "" {
		return prioritized(out, prio)
	}
	for _, it := range out {
		it.Children = prioritized(it.Children, prio)
	}
	return out
}

// prioritized puts the items with a priority first, P1 before P2 and so on, and keeps the order
// of the rest, at each level. A theme goes by its own priority, else by its most urgent open task's.
func prioritized(items []*todo.Item, prio map[string]int) []*todo.Item {
	if len(prio) == 0 {
		return items
	}
	var of func(it *todo.Item) int
	of = func(it *todo.Item) int {
		if p := prio[it.ID]; p > 0 {
			return p
		}
		best := 6 // none
		for _, c := range it.Children {
			if !c.Done {
				best = min(best, of(c))
			}
		}
		return best
	}
	out := slices.Clone(items)
	for _, it := range out {
		if len(it.Children) > 0 {
			it.Children = prioritized(it.Children, prio)
		}
	}
	slices.SortStableFunc(out, func(a, b *todo.Item) int { return of(a) - of(b) })
	return out
}

// ordered is the list in the order chosen, a copy.
func (v *todoView) ordered(items []*todo.Item) []*todo.Item {
	s := &v.list.State
	seen := func(it *todo.Item) float64 { return s.Seen[todo.KeyOf(it)] }
	switch sort := sortOf(s.Sort); sort {
	case "":
		return byName(items, seen)
	case "smallest", "biggest":
		out := slices.Clone(items)
		sign := map[string]int{"smallest": 1, "biggest": -1}[sort]
		size := func(it *todo.Item) int { return max(1, it.OpenTasks()) }
		slices.SortStableFunc(out, func(a, b *todo.Item) int { return sign * (size(a) - size(b)) })
		return out
	default:
		// A theme goes by its newest task (when it was last added to), both ways.
		return rank(items, seen, sort == "oldest")
	}
}

// byName is the default order, a copy: the themes from A to Z, the tasks without one last; in each,
// the tasks in the order they came.
func byName(items []*todo.Item, seen func(*todo.Item) float64) []*todo.Item {
	out := rank(items, seen, true)
	slices.SortStableFunc(out, func(a, b *todo.Item) int {
		if loose := a.Line < 0; loose != (b.Line < 0) { // see withOthers
			if loose {
				return 1
			}
			return -1
		}
		return strings.Compare(strings.ToLower(a.Name()), strings.ToLower(b.Name()))
	})
	return out
}

// rank sorts items, and their subitems, by a score, highest first (or lowest, ascending); equal
// ones stay in order. An item with subitems ranks by the highest of theirs, not by its own score.
// Subtasks, below a task, keep their order.
func rank(items []*todo.Item, score func(*todo.Item) float64, ascending bool) []*todo.Item {
	out, _ := rankBest(items, score, ascending, false)
	return out
}

func rankBest(items []*todo.Item, score func(*todo.Item) float64, ascending, steps bool) (out []*todo.Item, best float64) {
	type ranked struct {
		it   *todo.Item
		best float64
	}
	var list []ranked
	for i, it := range items {
		own := score(it)
		c := *it
		var sub float64
		c.Children, sub = rankBest(it.Children, score, ascending, !holdsTasks(it))
		r := ranked{&c, own}
		if len(c.Children) > 0 { // a theme ranks by its tasks, not by its own line
			r.best = sub
		}
		list = append(list, r)
		if i == 0 || r.best > best {
			best = r.best
		}
	}
	if steps { // of a task: they keep their order
		for _, r := range list {
			out = append(out, r.it)
		}
		return out, best
	}
	slices.SortStableFunc(list, func(a, b ranked) int {
		n := 0
		switch {
		case a.best > b.best:
			n = -1
		case a.best < b.best:
			n = 1
		}
		if ascending {
			n = -n
		}
		return n
	})
	for _, r := range list {
		out = append(out, r.it)
	}
	return out, best
}

// stamp notes when the list's items were first seen, all of them (not only those shown); the
// first time, from the list's history.
func (v *todoView) stamp(text string) {
	t := v.list
	items := todo.Parse(text)
	if t.State.Stamp(items, time.Now()) {
		idle(t.SaveView)
	}
	if t.State.SeenDated || v.dating {
		return
	}
	v.dating = true
	go func() {
		found := t.SeenFromHistory(items)
		t.Post(func() {
			v.dating = false
			for key, at := range found {
				if now, ok := t.State.Seen[key]; ok && at < now {
					t.State.Seen[key] = at
				}
			}
			t.State.SeenDated = true
			v.shown = ""
			t.SaveView()
		})
	}()
}
