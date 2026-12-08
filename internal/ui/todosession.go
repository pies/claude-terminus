package ui

import (
	"crypto/sha1"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/todo"
)

// The To Do list can show only the items about the session the window was used for last. How it
// tells them is chosen in a small popover: any of the three ways in todo.

// bySession is what the session filter knows: the talk it read last, and Claude's picks.
type bySession struct {
	talkPath string
	talkSize int64
	talkAt   time.Time
	talk     string
	picks    map[string]map[string]bool // by session and list
	picking  string                     // the key being picked now
	pickErr  string
}

var sessionWays = []struct{ way, text, tip string }{
	{todo.ByShared, "Same Jira task, MR or folder", "Items that name a Jira task or merge request the session talked about, or the session's folder"},
	{todo.BySources, "Noted by the updates", "Items each update of the list said came from the session"},
	{todo.ByClaude, "Picked by Claude", "Haiku reads the session and picks its items (a few seconds, again when the list changes)"},
}

// sessionButton opens the popover that chooses between all items and this session's.
func (v *todoView) sessionButton() *gtk.MenuButton {
	s := &v.list.State
	b := gtk.NewMenuButton()
	b.AddCSSClass("flat")
	b.SetVAlign(gtk.AlignCenter)
	b.SetTooltipText("Show all items, or only those about the session you used last in this window")
	box := vbox(4, "todo-session")
	all := gtk.NewCheckButtonWithLabel("Show all items")
	only := gtk.NewCheckButtonWithLabel("Only this session's items")
	only.SetGroup(all)
	box.Append(all)
	box.Append(only)
	var checks []*gtk.CheckButton
	for _, w := range sessionWays {
		c := gtk.NewCheckButtonWithLabel(w.text)
		c.SetTooltipText(w.tip)
		c.SetMarginStart(24)
		c.SetActive(slices.Contains(s.BySession, w.way))
		checks = append(checks, c)
		box.Append(c)
	}
	show := func() {
		on := s.SessionOnly && len(s.BySession) > 0
		b.SetLabel(map[bool]string{true: "This session", false: "All items"}[on])
		for _, c := range checks {
			c.SetSensitive(s.SessionOnly)
		}
	}
	only.SetActive(s.SessionOnly)
	all.SetActive(!s.SessionOnly)
	changed := func() {
		s.SessionOnly = only.Active()
		s.BySession = nil
		for i, c := range checks {
			if c.Active() {
				s.BySession = append(s.BySession, sessionWays[i].way)
			}
		}
		show()
		idle(v.list.SaveView)
	}
	only.ConnectToggled(changed)
	for _, c := range checks {
		c.ConnectToggled(changed)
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

// sessionTalk is what was said in a session, read again when it grew, at most every 10 s.
func (v *todoView) sessionTalk(id string) string {
	f := &v.filter2
	path := claude.FindTranscript(id)
	if path == "" {
		return ""
	}
	st, err := os.Stat(path)
	if err != nil {
		return ""
	}
	if path == f.talkPath && (st.Size() == f.talkSize || time.Since(f.talkAt) < 10*time.Second) {
		return f.talk
	}
	said, _, _ := claude.Talk(path, 0)
	var b strings.Builder
	for _, s := range said {
		b.WriteString(s.Text)
		b.WriteString("\n")
	}
	f.talkPath, f.talkSize, f.talkAt, f.talk = path, st.Size(), time.Now(), b.String()
	return f.talk
}

// sessionItems are the items about this session (by their todo.Same text), with how many ways
// found each, and a line that says what is shown; nil when the list shows all.
func (v *todoView) sessionItems(items []*todo.Item, text string) (map[string]int, string) {
	s, f := &v.list.State, &v.filter2
	if !flagOn(flagSessionFilter) || !s.SessionOnly || len(s.BySession) == 0 {
		return nil, ""
	}
	c := v.session()
	if c == nil {
		return map[string]int{}, "Only this session's items: there is no session in this window"
	}
	id, title := c.S.ID, c.Label()
	note := fmt.Sprintf("Only the items about %q", title)
	out := map[string]int{}
	add := func(found map[string]bool) {
		for text := range found {
			out[text]++
		}
	}
	talk := v.sessionTalk(id)
	if slices.Contains(s.BySession, todo.ByShared) {
		add(todo.Shared(items, talk, c.S.Cwd))
	}
	if slices.Contains(s.BySession, todo.BySources) {
		add(v.list.FromSources(id))
	}
	if slices.Contains(s.BySession, todo.ByClaude) && strings.TrimSpace(talk) != "" {
		key := fmt.Sprintf("%s %x", id, sha1.Sum([]byte(text)))
		if picked, ok := f.picks[key]; ok {
			add(picked)
		} else if f.picking == key {
			note += " · Claude is reading the session…"
		} else if f.picking == "" {
			f.picking, f.pickErr = key, ""
			note += " · Claude is reading the session…"
			list := v.list
			go func() {
				picked, err := list.Pick(items, title, talk)
				list.Post(func() {
					f.picking = ""
					if err != nil {
						f.pickErr = err.Error()
						picked = map[string]bool{}
					}
					if f.picks == nil {
						f.picks = map[string]map[string]bool{}
					}
					f.picks[key] = picked
					v.shown = ""
					v.render()
				})
			}()
		}
		if f.pickErr != "" {
			note += " · Claude couldn't pick: " + f.pickErr
		}
	}
	return out, note
}

// keepItems leaves the items found, with all they hold, and the themes that have any. Those
// found in more ways come first; an item inside one found is found as much, at least.
func keepItems(items []*todo.Item, found map[string]int) []*todo.Item {
	out, _ := keepFound(items, found, 0)
	return out
}

func keepFound(items []*todo.Item, found map[string]int, inherited int) (out []*todo.Item, best int) {
	var scores []int
	for _, it := range items {
		score := max(found[todo.Same(it.Text)], inherited)
		sub, subBest := keepFound(it.Children, found, score)
		if score == 0 && len(sub) == 0 {
			continue
		}
		c := *it
		c.Children = sub
		out = append(out, &c)
		scores = append(scores, max(score, subBest))
		best = max(best, score, subBest)
	}
	order := make([]int, len(out))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return scores[b] - scores[a] })
	sorted := make([]*todo.Item, len(out))
	for i, j := range order {
		sorted[i] = out[j]
	}
	return sorted, best
}
