package ui

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/todo"
)

// The To Do tab can sort the list: as Claude ranks it (most pressing first), by when items came,
// by how relevant they are to the session used last in the window, or by the themes' sizes.

var todoSorts = []struct{ sort, text, tip string }{
	{"relevant", "Most Relevant", "The items about the session you used last in this window on top: those that name the same Jira task, merge request or folder, and those the updates noted came from it"},
	{"", "Most Urgent", "As Claude ranks them at each update"},
	{"latest", "Newest", "The items that came last on top"},
	{"oldest", "Oldest", "The items that have been there longest on top"},
	{"smallest", "Smallest", "The themes with the fewest items on top"},
	{"biggest", "Biggest", "The themes with the most items on top"},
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
			if o.sort == s.Sort {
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
		r.SetActive(o.sort == s.Sort)
		r.ConnectToggled(func() {
			if r.Active() && s.Sort != o.sort {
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

// session is the conversation the window was used for last, nil if it has none.
func (v *todoView) session() *Conversation {
	if v.pane == nil {
		return nil
	}
	w := v.pane.win
	all := w.conversations()
	if w.lastConv != nil && slices.Contains(all, w.lastConv) {
		return w.lastConv
	}
	if c := w.current(); c != nil {
		return c
	}
	if len(all) > 0 {
		return all[0]
	}
	return nil
}

// talkCache is what was said in the session read last.
type talkCache struct {
	path string
	size int64
	at   time.Time
	talk string
}

// sessionTalk is what was said in a session, read again when it grew, at most every 10 s.
func (v *todoView) sessionTalk(id string) string {
	f := &v.talk
	path := claude.FindTranscript(id)
	if path == "" {
		return ""
	}
	st, err := os.Stat(path)
	if err != nil {
		return ""
	}
	if path == f.path && (st.Size() == f.size || time.Since(f.at) < 10*time.Second) {
		return f.talk
	}
	said, _, _ := claude.Talk(path, 0)
	var b strings.Builder
	for _, s := range said {
		b.WriteString(s.Text)
		b.WriteString("\n")
	}
	f.path, f.size, f.at, f.talk = path, st.Size(), time.Now(), b.String()
	return f.talk
}

// sorted is the list in the order chosen, and a line that says what it is sorted by ("" for
// Claude's order). All of it is a copy.
func (v *todoView) sorted(items []*todo.Item) ([]*todo.Item, string) {
	s := &v.list.State
	v.sessionAt = ""
	switch s.Sort {
	case "latest", "oldest":
		// A theme goes by its newest task (when it was last added to), both ways.
		out, _ := rank(items, func(it *todo.Item) float64 { return s.Seen[todo.KeyOf(it)] }, false, s.Sort == "oldest")
		return out, ""
	case "smallest", "biggest":
		out := slices.Clone(items)
		sign := map[string]int{"smallest": 1, "biggest": -1}[s.Sort]
		size := func(it *todo.Item) int { return max(1, len(it.Children)) }
		slices.SortStableFunc(out, func(a, b *todo.Item) int { return sign * (size(a) - size(b)) })
		return out, ""
	case "relevant":
		c := v.session()
		if c == nil {
			return items, "There is no session in this window to sort by"
		}
		v.sessionAt = c.S.ID
		found := map[string]float64{}
		for _, ways := range []map[string]bool{todo.Shared(items, v.sessionTalk(c.S.ID), c.S.Cwd), v.list.FromSources(c.S.ID)} {
			for text := range ways {
				found[text]++
			}
		}
		out, _ := rank(items, func(it *todo.Item) float64 { return found[todo.KeyOf(it)] }, true, false)
		return out, fmt.Sprintf("The items about %q first", c.Label())
	}
	return items, ""
}

// rank sorts items, and their subitems, by a score, highest first (or lowest, ascending); equal
// ones stay in order. An item with subitems ranks by the highest of theirs, not by its own score. With inherit, a subitem
// scores at least what the item that holds it does (a theme found makes its tasks found).
func rank(items []*todo.Item, score func(*todo.Item) float64, inherit, ascending bool) ([]*todo.Item, float64) {
	return rankFrom(items, score, inherit, ascending, 0)
}

func rankFrom(items []*todo.Item, score func(*todo.Item) float64, inherit, ascending bool, from float64) (out []*todo.Item, best float64) {
	type ranked struct {
		it   *todo.Item
		best float64
	}
	var list []ranked
	for i, it := range items {
		own := score(it)
		if inherit {
			own = max(own, from)
		}
		c := *it
		var sub float64
		c.Children, sub = rankFrom(it.Children, score, inherit, ascending, own)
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
