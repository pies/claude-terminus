package ui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"claude-terminus/internal/claude"
)

// The states of a tab, those that need the user first.
var tabStates = []struct{ name, icon, css, text, count string }{
	{"waiting", "dialog-question-symbolic", "warning", "", "waiting for you"},
	{"error", "dialog-error-symbolic", "error", "", "stopped with an error"},
	{"done", "object-select-symbolic", "success", "Finished, not looked at yet", "finished, not looked at"},
	{"working", "", "", "Working", "working"},
	{"idle", "", "", "Idle", "idle"},
	{"", "", "", "Not started", ""},
}

// tabState is the index of a conversation's state in tabStates, and it in words.
func (c *Conversation) tabState() (int, string) {
	name := c.S.State()
	if name == "idle" && c.pane != nil && c.pane.view.Page(c).NeedsAttention() {
		name = "done"
	}
	if c.running != nil && name == "idle" {
		name = "working"
	}
	i := slices.IndexFunc(tabStates, func(s struct{ name, icon, css, text, count string }) bool { return s.name == name })
	text := tabStates[i].text
	switch {
	case name == "waiting":
		text = c.S.WaitingText()
		if p := c.S.Pending[0]; !p.IsQuestion() {
			text = "Needs your permission: " + strings.SplitN(p.Detail(), "\n", 2)[0]
		}
	case name == "error":
		text = strings.SplitN(c.S.Error, "\n", 2)[0]
	case name == "working" && c.S.Compacting:
		text = "Compacting the conversation"
	case name == "" && c.opened:
		text = "Not running"
	}
	if b := c.S.BackgroundText(); b != "" {
		text += " · " + b + " running"
	}
	return i, text
}

// overview lists the tabs of all windows, to see how they are and to go to one.
func (w *Window) overview() {
	d := newListDialog("All Sessions", "Search tabs", 760, 600)
	summary := label("", "dim-label")
	summary.SetMarginStart(20)
	summary.SetMarginBottom(6)
	d.view.AddTopBar(summary)

	type item struct {
		c           *Conversation
		state       int
		title, text string
		window      string
	}
	row := func(it item) gtk.Widgetter {
		line := hbox(12)
		line.SetMarginTop(8)
		line.SetMarginBottom(8)
		line.SetMarginStart(12)
		line.SetMarginEnd(12)
		st := tabStates[it.state]
		switch {
		case st.name == "working":
			s := adw.NewSpinner()
			s.SetSizeRequest(16, 16)
			line.Append(s)
		case st.icon != "":
			i := gtk.NewImageFromIconName(st.icon)
			i.AddCSSClass(st.css)
			line.Append(i)
		default:
			gap := hbox(0)
			gap.SetSizeRequest(16, 16)
			line.Append(gap)
		}
		texts := vbox(2)
		title, text := label(it.title), label(it.text, "dim-label", "caption")
		for _, l := range []*gtk.Label{title, text} {
			l.SetEllipsize(pango.EllipsizeEnd)
			texts.Append(l)
		}
		text.SetTooltipText(it.text)
		line.Append(texts)
		return line
	}
	var shown []item
	query := ""
	fill := func() {
		var items []item
		counts := make([]int, len(tabStates))
		words := strings.Fields(strings.ToLower(d.search.Text()))
		for n, o := range w.app.windows {
			name := fmt.Sprintf("Window %d", n+1)
			if o.project != nil {
				name = o.project.Label()
			}
			if o == w {
				name += " (this window)"
			}
			var here []item
			for _, c := range o.conversations() {
				state, text := c.tabState()
				counts[state]++
				it := item{c, state, c.Label(), text + " · " + claude.ShortPath(c.S.Cwd), name}
				found := strings.ToLower(it.title + " " + it.text + " " + name)
				if !slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(found, word) }) {
					here = append(here, it)
				}
			}
			slices.SortStableFunc(here, func(a, b item) int { return a.state - b.state })
			items = append(items, here...)
		}
		var parts []string
		for i, n := range counts {
			if n > 0 && tabStates[i].count != "" {
				parts = append(parts, fmt.Sprintf("%d %s", n, tabStates[i].count))
			}
		}
		show(summary, strings.Join(parts, " · "))
		if len(d.runs) > 0 && slices.Equal(items, shown) && query == d.search.Text() {
			return
		}
		// What was chosen stays so, unless the search is another one.
		var chosen *Conversation
		if r := d.list.SelectedRow(); r != nil && query == d.search.Text() {
			if i := d.item(r.Index()); i >= 0 && i < len(shown) {
				chosen = shown[i].c
			}
		}
		shown, query = items, d.search.Text()
		d.clear()
		window := ""
		for _, it := range items {
			if it.window != window {
				window = it.window
				d.heading(window)
			}
			d.add(row(it), func() { w.app.focus(it.c) })
			if it.c == chosen {
				d.selectRow(len(d.runs) - 1)
			}
		}
		if len(items) == 0 {
			d.heading("No tabs found")
		}
		if d.list.SelectedRow() == nil {
			d.selectFirst()
		}
	}
	d.search.ConnectSearchChanged(fill)
	open := true
	d.ConnectClosed(func() { open = false; w.refocus() })
	glib.TimeoutAdd(1000, func() bool {
		if open {
			fill()
		}
		return open
	})
	fill()
	d.Present(w)
}
