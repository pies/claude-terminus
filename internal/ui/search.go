package ui

import (
	"fmt"
	"strings"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"claude-terminus/internal/claude"
)

const found = 200 // prompts listed at most

var scopes = []string{"session", "project", "everywhere"}

// promptSearch is Ctrl+Shift+H: a list of earlier prompts over the prompt field.
type promptSearch struct {
	c       *Conversation
	pop     *gtk.Popover
	box     *gtk.Box
	title   *gtk.Label
	entry   *gtk.Entry
	list    *pickList
	preview *gtk.Label

	on      bool
	scope   int
	all     []claude.OldPrompt
	cut     bool
	matches []claude.OldPrompt
}

func newPromptSearch(c *Conversation, over gtk.Widgetter) *promptSearch {
	s := &promptSearch{c: c, scope: 1, title: label(""), entry: gtk.NewEntry(), list: newPickList(260),
		preview: wrapped("", "conv-pick-preview", "dim-label"), box: vbox(6, "conv-picker")}
	s.entry.SetPlaceholderText("Filter history…")
	s.entry.ConnectChanged(s.fill)
	keys := gtk.NewEventControllerKey()
	keys.SetPropagationPhase(gtk.PhaseCapture)
	keys.ConnectKeyPressed(func(key, _ uint, state gdk.ModifierType) bool {
		return s.key(key, state&gtk.AcceleratorGetDefaultModMask())
	})
	s.entry.AddController(keys)
	s.list.list.ConnectRowSelected(func(*gtk.ListBoxRow) { s.show() })
	s.list.list.ConnectRowActivated(func(*gtk.ListBoxRow) { s.end(true, false) })
	s.preview.SetLines(6)
	s.preview.SetEllipsize(pango.EllipsizeEnd)
	s.box.SetMarginTop(6)
	s.box.SetMarginBottom(6)
	s.box.SetMarginStart(6)
	s.box.SetMarginEnd(6)
	s.box.Append(s.title)
	s.box.Append(s.entry)
	s.box.Append(s.list)
	s.box.Append(s.preview)
	s.pop = gtk.NewPopover()
	s.pop.SetChild(s.box)
	s.pop.SetPosition(gtk.PosTop)
	s.pop.SetHasArrow(false)
	// It does not take the mouse for itself: without a grab, it cannot be refused one and stay
	// invisible. A click next to it gives the focus back to the prompt, which closes it.
	s.pop.SetAutohide(false)
	c.entry.NotifyProperty("has-focus", func() {
		if c.entry.HasFocus() {
			s.end(false, false)
		}
	})
	s.pop.SetParent(over)
	return s
}

func (s *promptSearch) start() {
	c := s.c
	s.all, s.cut = claude.OldPrompts(c.Account)
	if c.histI == -1 {
		c.draft = c.prompt()
	}
	s.on = true
	s.box.SetSizeRequest(max(400, c.Width()-48), -1)
	filter := strings.TrimSpace(c.draft)
	if strings.Contains(filter, "\n") {
		filter = ""
	}
	s.entry.SetText(filter)
	s.fill()
	s.pop.Popup()
	s.entry.GrabFocus()
	s.entry.SetPosition(-1)
}

// fill lists the prompts in the scope that match, newest first, each once.
func (s *promptSearch) fill() {
	if !s.on {
		return
	}
	// This session's on top, each part in its own order, each text once.
	seen := map[string]bool{}
	filter := strings.TrimSpace(s.entry.Text())
	part := func(mine bool) []claude.OldPrompt {
		var items []claude.OldPrompt
		for _, p := range s.all {
			if seen[p.Text] || (p.Session == s.c.S.ID) != mine || s.scope == 1 && p.Project != s.c.S.Cwd {
				continue
			}
			seen[p.Text] = true
			items = append(items, p)
		}
		return claude.Ranked(items, filter, func(p claude.OldPrompt) string { return p.Text })
	}
	items := part(true)
	if s.scope > 0 {
		items = append(items, part(false)...)
	}
	s.matches = items[:min(found, len(items))]
	more := ""
	if s.cut {
		more = fmt.Sprintf(" <span alpha='55%%'>· newest %d only</span>", len(s.all))
	}
	s.title.SetMarkup(fmt.Sprintf("<b>Search prompts</b> <span foreground='#d97757'>· %s</span>%s  <span alpha='55%%'>%d</span>",
		scopes[s.scope], more, len(items)))
	s.title.SetTooltipText("Ctrl+S: this session, this project or everywhere")
	s.list.clear()
	for _, p := range s.matches {
		when := label(claude.ShortAgo(p.Time), "dim-label")
		when.SetWidthChars(6)
		first, _, _ := strings.Cut(strings.TrimSpace(clean(p.Text)), "\n")
		text := label(first)
		text.SetHExpand(true)
		text.SetEllipsize(pango.EllipsizeEnd)
		line := hbox(10)
		line.Append(when)
		line.Append(text)
		s.list.add(line)
	}
	s.show()
}

func (s *promptSearch) chosen() (string, bool) {
	if i := s.list.selected(); i >= 0 && i < len(s.matches) {
		return s.matches[i].Text, true
	}
	return "", false
}

func (s *promptSearch) show() {
	text, ok := s.chosen()
	if !ok {
		text = "No matching prompt"
	}
	s.preview.SetText(cutLines(strings.TrimSpace(clean(text)), 20))
}

// key: Up, Down and Ctrl+Shift+H choose, Ctrl+S changes the scope, Enter sends the prompt, Tab or
// Esc puts it in the field to edit, Ctrl+C puts back what was there.
func (s *promptSearch) key(key uint, mods gdk.ModifierType) bool {
	ctrl := mods == gdk.ControlMask
	switch {
	case mods == gdk.ControlMask|gdk.ShiftMask && (key == gdk.KEY_H || key == gdk.KEY_h), mac && ctrl && key == gdk.KEY_r, key == gdk.KEY_Down && mods == 0:
		s.list.move(1)
	case key == gdk.KEY_Up && mods == 0:
		s.list.move(-1)
	case ctrl && key == gdk.KEY_s:
		s.scope = (s.scope + 1) % len(scopes)
		s.fill()
	case (key == gdk.KEY_Return || key == gdk.KEY_KP_Enter) && mods == 0:
		s.end(true, true)
	case (key == gdk.KEY_Tab || key == gdk.KEY_Escape) && mods == 0:
		s.end(true, false)
	case ctrl && (key == gdk.KEY_c || key == gdk.KEY_g):
		s.end(false, false)
	default:
		return false
	}
	return true
}

func (s *promptSearch) end(keep, send bool) {
	if !s.on {
		return
	}
	s.on = false
	text, ok := s.chosen()
	if !keep || !ok {
		text, send = s.c.draft, false
	}
	s.pop.Popdown()
	s.c.setPrompt(text, true)
	s.c.histI = -1
	s.c.showPosition()
	s.c.entry.GrabFocus()
	if send {
		s.c.submit()
	}
}
