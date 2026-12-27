package ui

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/markdown"
)

type question struct {
	Question    string `json:"question"`
	MultiSelect bool   `json:"multiSelect"`
	Options     []struct {
		Label       string `json:"label"`
		Description string `json:"description"`
	} `json:"options"`
}

// card is a permission request or a question, with its buttons. They are numbered: 1, 2, 3
// in an empty prompt choose them too (Enter the first, Esc the last).
type card struct {
	*gtk.ListBoxRow
	s       *claude.Session
	p       *claude.Permission
	options []func()
}

// newCard: files are looked for from the folder filesFrom ("": not at all).
func newCard(s *claude.Session, p *claude.Permission, cwd, filesFrom string) *card {
	c := &card{s: s, p: p}
	box := vbox(8, "card", "conv-card")
	c.ListBoxRow = row(box, "conv-request")
	args := claude.ParseArgs(p.Req.Input)
	if p.IsQuestion() {
		var in struct {
			Questions []question `json:"questions"`
		}
		if json.Unmarshal(p.Req.Input, &in) == nil && len(in.Questions) > 0 {
			c.ask(box, in.Questions)
			return c
		}
	}
	plan := p.Req.ToolName == "ExitPlanMode"
	if plan {
		box.Append(label("Claude's plan", "heading"))
	} else {
		box.Append(label("Allow "+p.Name()+"?", "heading"))
		if d := p.Req.Description; d != "" && d != claude.Short(args.Str("file_path"), cwd) {
			box.Append(wrapped(p.Req.Description, "dim-label"))
		}
	}
	hunks := claude.ProposedHunks(p.Req.ToolName, p.Req.Input)
	switch {
	case plan && args.Str("plan") != "":
		box.Append(markdownBox(args.Str("plan"), filesFrom))
	case p.Req.ToolName == "Bash":
		box.Append(textView("$ "+args.Str("command"), "side-mono"))
	case len(hunks) > 0:
		path := args.Str("file_path")
		l := label(claude.Short(path, cwd), "caption")
		l.SetEllipsize(pango.EllipsizeStart)
		box.Append(l)
		box.Append(diffView([]claude.Change{{Path: path, Hunks: hunks}}, cwd))
	case len(args) > 0:
		if text, err := json.MarshalIndent(args, "", "  "); err == nil {
			box.Append(textView(string(text), "side-mono"))
		}
	}
	buttons := hbox(8)
	add := func(text string, f func()) { c.button(buttons, text, f) }
	if plan {
		add("Approve", func() { s.Allow(p, false) })
	} else {
		add("Allow", func() { s.Allow(p, false) })
	}
	if always := alwaysLabel(p.Req.Suggestions); always != "" {
		add(always, func() { s.Allow(p, true) })
	}
	if plan {
		add("Keep Planning", func() { s.Deny(p, "") })
	} else {
		add("Deny", func() { s.Deny(p, "") })
	}
	box.Append(buttons)
	return c
}

func (c *card) button(box *gtk.Box, text string, f func()) *gtk.Button {
	c.options = append(c.options, f)
	l := gtk.NewLabel("")
	l.SetMarkup(fmt.Sprintf("<span size='small' alpha='60%%'>%d</span>  %s", len(c.options), markdown.Escape(text)))
	b := gtk.NewButton()
	b.SetChild(l)
	if len(c.options) == 1 {
		b.AddCSSClass("suggested-action")
	}
	b.ConnectClicked(f)
	box.Append(b)
	return b
}

func alwaysLabel(suggestions []json.RawMessage) string {
	if len(suggestions) == 0 {
		return ""
	}
	var first struct{ Type, Mode string }
	json.Unmarshal(suggestions[0], &first)
	if first.Type == "setMode" && first.Mode == "acceptEdits" {
		return "Allow All Edits This Session"
	}
	return "Always Allow"
}

// ask shows Claude's questions. A single one with a single answer is answered with a click,
// several are sent together.
func (c *card) ask(box *gtk.Box, questions []question) {
	direct := len(questions) == 1 && !questions[0].MultiSelect
	chosen := make([]map[string]bool, len(questions))
	own := make([]*gtk.Entry, len(questions))
	send := gtk.NewButtonWithLabel("Answer")
	send.AddCSSClass("suggested-action")
	send.SetSensitive(false)
	answer := func() {
		answers := map[string]string{}
		for i, q := range questions {
			var picked []string
			for _, o := range q.Options {
				if chosen[i][o.Label] {
					picked = append(picked, o.Label)
				}
			}
			if text := strings.TrimSpace(own[i].Text()); text != "" {
				if !q.MultiSelect {
					picked = nil
				}
				picked = append(picked, text)
			}
			if len(picked) == 0 {
				return
			}
			answers[q.Question] = strings.Join(picked, ", ")
		}
		c.s.Answer(c.p, answers)
	}
	check := func() {
		ready := true
		for i, set := range chosen {
			any := strings.TrimSpace(own[i].Text()) != ""
			for _, on := range set {
				any = any || on
			}
			ready = ready && any
		}
		send.SetSensitive(ready)
		send.SetVisible(ready || !direct)
	}
	send.SetVisible(!direct)
	for i := range questions {
		e := gtk.NewEntry()
		e.SetPlaceholderText("Something else…")
		e.ConnectChanged(check)
		e.ConnectActivate(answer)
		own[i] = e
	}
	for i, q := range questions {
		chosen[i] = map[string]bool{}
		box.Append(wrapped(q.Question, "heading"))
		list := vbox(6)
		var group *gtk.CheckButton
		for _, o := range q.Options {
			text := vbox(0)
			if direct {
				b := gtk.NewButton()
				text.Append(wrapped(fmt.Sprintf("%d  %s", len(c.options)+1, o.Label)))
				pick := func() { own[i].SetText(""); chosen[i][o.Label] = true; answer() }
				c.options = append(c.options, pick)
				b.ConnectClicked(pick)
				if o.Description != "" {
					text.Append(wrapped(o.Description, "caption", "dim-label"))
				}
				b.SetChild(text)
				list.Append(b)
				continue
			}
			text.Append(wrapped(o.Label))
			if o.Description != "" {
				text.Append(wrapped(o.Description, "caption", "dim-label"))
			}
			b := gtk.NewCheckButton()
			b.SetChild(text)
			if !q.MultiSelect {
				if group == nil {
					group = b
				} else {
					b.SetGroup(group)
				}
			}
			b.ConnectToggled(func() {
				chosen[i][o.Label] = b.Active()
				check()
			})
			list.Append(b)
		}
		list.Append(own[i])
		box.Append(list)
	}
	buttons := hbox(8)
	send.ConnectClicked(answer)
	buttons.Append(send)
	skip := gtk.NewButtonWithLabel("Skip")
	skipIt := func() { c.s.Deny(c.p, "The user skipped the question.") }
	skip.ConnectClicked(skipIt)
	buttons.Append(skip)
	box.Append(buttons)
	if direct {
		c.options = append(c.options, skipIt)
	}
}

// choose presses the button with this number.
func (c *card) choose(n int) bool {
	if !c.p.Open || n < 1 || n > len(c.options) {
		return false
	}
	c.options[n-1]()
	return true
}

func (c *card) settled() {
	l := label(c.p.Verdict+": "+c.p.Name(), "caption", "dim-label")
	l.SetMarginStart(8)
	c.SetChild(l)
}
