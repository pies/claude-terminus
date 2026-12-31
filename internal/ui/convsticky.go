package ui

import (
	"strings"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"
)

// The prompt of what shows: when the user has scrolled up, and some of Claude's answer shows without
// the prompt it answers, that prompt is at the top of the conversation, and a click goes to it.

type promptRef struct {
	row  *gtk.ListBoxRow
	text string
}

// addPrompt shows a prompt of the user's, and keeps it for the top.
func (c *Conversation) addPrompt(text string, images []string) {
	r := userRow(text, images, c.filesFrom())
	c.prompts = append(c.prompts, promptRef{r, text})
	c.add(r)
}

// newPinned makes the bar at the top that shows the prompt.
func (c *Conversation) newPinned() *gtk.Button {
	l := label("", "conv-pinned-text")
	l.SetEllipsize(pango.EllipsizeEnd)
	l.SetLines(1)
	b := gtk.NewButton()
	b.SetChild(l)
	b.SetCSSClasses([]string{"conv-pinned"})
	b.SetHAlign(gtk.AlignFill)
	b.SetVAlign(gtk.AlignStart)
	b.SetFocusOnClick(false)
	b.SetVisible(false)
	b.ConnectClicked(func() {
		if r := c.pinnedRow; r != nil {
			to := func() {
				if top, _, ok := c.rowSpan(r); ok {
					c.stick = false
					// At the very top: nothing above it shows, so the bar goes.
					c.scroll.VAdjustment().SetValue(top)
					c.showDown()
				}
			}
			if c.isEarlier(r) {
				c.showEarlier(r.Index())
				after(150, func() bool { to(); return false }) // once it has its place
			} else {
				to()
			}
		}
		c.Focus()
	})
	return b
}

// rowSpan is where a row is in the list: its top and bottom.
func (c *Conversation) rowSpan(r *gtk.ListBoxRow) (top, bottom float64, ok bool) {
	b, ok := r.ComputeBounds(c.list)
	if !ok {
		return 0, 0, false // no longer in the list
	}
	return float64(b.Y()), float64(b.Y() + b.Height()), true
}

// rowAbove is where the shown row before r ends; 0 with none.
func (c *Conversation) rowAbove(r *gtk.ListBoxRow) float64 {
	for i := r.Index() - 1; i >= 0; i-- {
		if p := c.list.RowAtIndex(i); p != nil && p.Visible() {
			if _, bottom, ok := c.rowSpan(p); ok {
				return bottom
			}
		}
	}
	return 0
}

// showPinned shows the prompt of the answer at the top of the view, if it is out of sight and
// the view isn't at its end.
func (c *Conversation) showPinned() {
	if c.pinned == nil {
		return
	}
	if c.stick { // at the end, following it: the prompt is for looking back
		c.unpin()
		return
	}
	at := c.scroll.VAdjustment().Value()
	spans := make([]promptSpan, len(c.prompts))
	for i, p := range c.prompts {
		if c.isEarlier(p.row) {
			spans[i] = promptSpan{} // hidden, above all that shows
			continue
		}
		spans[i] = promptSpan{-1, -1, 0} // gone: never above
		if t, b, ok := c.rowSpan(p.row); ok {
			spans[i] = promptSpan{t, b, c.rowAbove(p.row)}
		}
	}
	i := pinnedPrompt(spans, at)
	if i < 0 {
		c.unpin()
		return
	}
	p := c.prompts[i]
	if c.pinnedRow != p.row {
		c.pinnedRow = p.row
		line := strings.Join(strings.Fields(p.text), " ")
		c.pinned.Child().(*gtk.Label).SetText(cmpOr(line, "(a picture)"))
		c.pinned.SetTooltipText(cutLines(p.text, 12) + "\n\nClick to go to it")
	}
	c.pinned.SetVisible(true)
}

func (c *Conversation) unpin() {
	c.pinnedRow = nil
	c.pinned.SetVisible(false)
}

// promptSpan is where a prompt's row is in the list, and where the row above it ends.
type promptSpan struct{ top, bottom, above float64 }

// peek is how much of a row has to be in sight for some of its text to show.
const peek = 8

// pinnedPrompt is which prompt to pin, of those given in order, when the view starts at top: the
// last one that starts above it, if it is wholly out of sight and some of its answer shows: not
// when the next prompt is at the top, with nothing above it. -1 for none. A span below 0 is a
// prompt not shown.
func pinnedPrompt(spans []promptSpan, top float64) int {
	for i := len(spans) - 1; i >= 0; i-- {
		if s := spans[i]; s.top >= 0 && s.top < top {
			if s.bottom > top {
				return -1 // it still shows, in part
			}
			if i+1 < len(spans) && spans[i+1].top >= 0 && spans[i+1].above <= top+peek {
				return -1
			}
			return i
		}
	}
	return -1
}
