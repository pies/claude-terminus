package ui

import (
	"strings"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"
)

// The prompt of what shows: when the user's prompt of the answer being read has scrolled out
// of sight above, it stays at the top of the conversation, and a click goes back to it.

type promptRef struct {
	row  *gtk.ListBoxRow
	text string
}

// addPrompt shows a prompt of the user's, and keeps it for the top.
func (c *Conversation) addPrompt(text string, images []string) {
	r := userRow(text, images, c.S.Cwd)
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
			if top, _, ok := c.rowSpan(r); ok {
				c.stick = false
				// Under the bar, which then pins an earlier prompt.
				c.scroll.VAdjustment().SetValue(max(0, top-float64(b.Height())-14))
				c.showDown()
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

// showPinned shows the prompt of what is at the top of the view, if it is out of sight.
func (c *Conversation) showPinned() {
	if c.pinned == nil {
		return
	}
	at := c.scroll.VAdjustment().Value()
	spans := make([][2]float64, len(c.prompts))
	for i, p := range c.prompts {
		spans[i] = [2]float64{-1, -1} // gone: never above
		if t, b, ok := c.rowSpan(p.row); ok {
			spans[i] = [2]float64{t, b}
		}
	}
	i := pinnedPrompt(spans, at)
	if i < 0 {
		c.pinnedRow = nil
		c.pinned.SetVisible(false)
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

// pinnedPrompt is which prompt to pin, of those whose spans (top, bottom) are given in order,
// when the view starts at top: the last one that starts above it, if it is wholly out of sight;
// -1 for none. A span below 0 is a prompt not shown.
func pinnedPrompt(spans [][2]float64, top float64) int {
	for i := len(spans) - 1; i >= 0; i-- {
		if s := spans[i]; s[0] >= 0 && s[0] < top {
			if s[1] > top {
				return -1 // it still shows, in part
			}
			return i
		}
	}
	return -1
}
