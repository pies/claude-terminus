package ui

import (
	"slices"
	"time"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"claude-terminus/internal/todo"
)

// The To Do tab sorts the list by when items came, or by the themes' sizes.

var todoSorts = []struct{ sort, text, tip string }{
	{"", "Newest", "The items that came last on top"},
	{"oldest", "Oldest", "The items that have been there longest on top"},
	{"smallest", "Smallest", "The themes with the fewest items on top"},
	{"biggest", "Biggest", "The themes with the most items on top"},
}

// sortOf is how the list is sorted: a sort no longer offered (or "latest", as Newest was saved)
// sorts it newest first.
func sortOf(s string) string {
	for _, o := range todoSorts {
		if o.sort == s {
			return s
		}
	}
	return ""
}

// sortButton chooses how the list is sorted.
func (v *todoView) sortButton() *gtk.MenuButton {
	s := &v.list.State
	b := gtk.NewMenuButton()
	b.AddCSSClass("flat")
	b.SetVAlign(gtk.AlignCenter)
	b.SetIconName("view-sort-descending-symbolic")
	box := vbox(4, "todo-session")
	var first *gtk.CheckButton
	show := func() {
		for _, o := range todoSorts {
			if o.sort == sortOf(s.Sort) {
				b.SetTooltipText("Sort: " + o.text)
			}
		}
	}
	for _, o := range todoSorts {
		r := gtk.NewCheckButtonWithLabel(o.text)
		r.SetTooltipText(o.tip)
		if first == nil {
			first = r
		} else {
			r.SetGroup(first)
		}
		r.SetActive(o.sort == sortOf(s.Sort))
		r.ConnectToggled(func() {
			if r.Active() && sortOf(s.Sort) != o.sort {
				s.Sort = o.sort
				show()
				idle(v.list.SaveView)
			}
		})
		box.Append(r)
	}
	pop := gtk.NewPopover()
	pop.SetChild(box)
	b.SetPopover(pop)
	show()
	return b
}

// sorted is the list in the order chosen, a copy.
func (v *todoView) sorted(items []*todo.Item) []*todo.Item {
	s := &v.list.State
	switch sort := sortOf(s.Sort); sort {
	case "smallest", "biggest":
		out := slices.Clone(items)
		sign := map[string]int{"smallest": 1, "biggest": -1}[sort]
		size := func(it *todo.Item) int { return max(1, len(it.Children)) }
		slices.SortStableFunc(out, func(a, b *todo.Item) int { return sign * (size(a) - size(b)) })
		return out
	default:
		// A theme goes by its newest task (when it was last added to), both ways.
		return rank(items, func(it *todo.Item) float64 { return s.Seen[todo.KeyOf(it)] }, sort == "oldest")
	}
}

// rank sorts items, and their subitems, by a score, highest first (or lowest, ascending); equal
// ones stay in order. An item with subitems ranks by the highest of theirs, not by its own score.
func rank(items []*todo.Item, score func(*todo.Item) float64, ascending bool) []*todo.Item {
	out, _ := rankBest(items, score, ascending)
	return out
}

func rankBest(items []*todo.Item, score func(*todo.Item) float64, ascending bool) (out []*todo.Item, best float64) {
	type ranked struct {
		it   *todo.Item
		best float64
	}
	var list []ranked
	for i, it := range items {
		own := score(it)
		c := *it
		var sub float64
		c.Children, sub = rankBest(it.Children, score, ascending)
		r := ranked{&c, own}
		if len(c.Children) > 0 { // a theme ranks by its tasks, not by its own line
			r.best = sub
		}
		list = append(list, r)
		if i == 0 || r.best > best {
			best = r.best
		}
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
