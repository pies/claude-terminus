package ui

import (
	"fmt"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/graphene"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"claude-terminus/internal/code"
)

// finder searches in what a conversation shows, from its end backwards.
type finder struct {
	*gtk.Revealer
	c       *Conversation
	entry   *gtk.SearchEntry
	status  *gtk.Label
	matches []match
	at      int
}

func newFinder(c *Conversation) *finder {
	f := &finder{Revealer: gtk.NewRevealer(), c: c, entry: gtk.NewSearchEntry(), status: label("", "dim-label", "caption", "numeric")}
	f.entry.SetPlaceholderText("Search in this conversation")
	f.entry.SetHExpand(true)
	f.entry.SetSearchDelay(120)
	f.entry.ConnectSearchChanged(f.find)
	f.entry.ConnectActivate(func() { f.step(-1) })
	f.entry.ConnectPreviousMatch(func() { f.step(-1) })
	f.entry.ConnectNextMatch(func() { f.step(1) })
	f.entry.ConnectStopSearch(f.close)
	keys := gtk.NewEventControllerKey()
	keys.SetPropagationPhase(gtk.PhaseCapture)
	keys.ConnectKeyPressed(func(key, _ uint, mods gdk.ModifierType) bool {
		switch {
		case key == gdk.KEY_Up, (key == gdk.KEY_Return || key == gdk.KEY_KP_Enter) && mods&gdk.ShiftMask == 0:
			f.step(-1)
		case key == gdk.KEY_Down, key == gdk.KEY_Return, key == gdk.KEY_KP_Enter:
			f.step(1)
		default:
			return false
		}
		return true
	})
	control(f.entry, keys)
	line := hbox(6, "file-bar")
	line.Append(f.entry)
	line.Append(f.status)
	line.Append(iconButton("go-up-symbolic", "Earlier (Enter)", func() { f.step(-1) }))
	line.Append(iconButton("go-down-symbolic", "Later (Shift+Enter)", func() { f.step(1) }))
	line.Append(iconButton("window-close-symbolic", "Close (Esc)", f.close))
	f.SetChild(line)
	return f
}

func (c *Conversation) startSearch() {
	c.find.SetRevealChild(true)
	c.find.entry.GrabFocus()
	c.find.entry.SelectRegion(0, -1)
}

func (f *finder) close() {
	f.mark(false)
	f.matches = nil
	f.entry.SetText("")
	f.status.SetText("")
	f.SetRevealChild(false)
	f.c.Focus()
}

// mark shows the current match, or no longer does.
func (f *finder) mark(on bool) {
	if f.at < 0 || f.at >= len(f.matches) {
		return
	}
	if m := f.matches[f.at]; on {
		m.label.SelectRegion(m.from, m.to)
	} else {
		m.label.SelectRegion(0, 0)
	}
}

func (f *finder) find() {
	f.mark(false)
	f.matches, f.at = nil, -1
	what := f.entry.Text()
	if what == "" {
		f.status.SetText("")
		return
	}
	for _, l := range labelsIn(f.c.list, nil) {
		if !l.Selectable() || !l.Mapped() && f.c.hiddenRow(l) == 0 { // of a folded row
			continue
		}
		for _, m := range code.Find(l.Text(), what, 1000) {
			f.matches = append(f.matches, match{l, m[0], m[1]})
		}
	}
	if len(f.matches) == 0 {
		f.status.SetText("not found")
		return
	}
	f.at = len(f.matches)
	f.step(-1)
}

func (f *finder) step(by int) {
	n := len(f.matches)
	if n == 0 {
		return
	}
	f.mark(false)
	f.at = (f.at + by + n) % n
	m := f.matches[f.at]
	if !m.label.Mapped() {
		if row := f.c.hiddenRow(m.label); row > 0 { // an older one: it gets its place first
			f.c.showEarlier(row - 10)
			f.c.fromEnd = 0
			after(150, func() bool {
				if m.label.Mapped() && f.at >= 0 && f.at < len(f.matches) && f.matches[f.at] == m {
					f.step(0)
				}
				return false
			})
			return
		}
		f.find() // it has gone meanwhile, as a card does
		return
	}
	f.mark(true)
	f.status.SetText(fmt.Sprintf("%d of %d", f.at+1, n))
	scrollToMatch(m, f.c.list, f.c.scroll)
}

// scrollToMatch brings it into view, unless it is.
func scrollToMatch(m match, page gtk.Widgetter, scroll *gtk.ScrolledWindow) {
	index := len(string([]rune(m.label.Text())[:m.from]))
	y := float32(m.label.Layout().IndexToPos(index).Y()) / pango.SCALE
	if p, ok := m.label.ComputePoint(page, graphene.NewPointAlloc().Init(0, y)); ok {
		adj := scroll.VAdjustment()
		if at := float64(p.Y()); at < adj.Value()+20 || at > adj.Value()+adj.PageSize()-60 {
			adj.SetValue(at - adj.PageSize()*0.3)
		}
	}
}
