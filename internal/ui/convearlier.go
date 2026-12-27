package ui

import (
	"fmt"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

// GTK styles, measures and maps every row of a conversation each time its tab shows, about half
// a millisecond each: with thousands of rows, going to the tab took a second. So only the last
// rows show; the ones before are hidden, and a button at the top shows more of them.

const (
	rowsShown = 150 // of a conversation, after the older ones were hidden
	rowsSlack = 50  // more than that before some are hidden, so that it isn't done for each row
	rowsMore  = 200 // shown by a click on the button
)

// hideFrom is the first row to show of n, when from is the first one now.
func hideFrom(n, from int) int {
	if n-from <= rowsShown+rowsSlack {
		return from
	}
	return n - rowsShown
}

// hideEarlier hides the older rows, if many show. Not while the user reads further up or
// searches: what they look at stays.
func (c *Conversation) hideEarlier() {
	if !c.stick || c.find == nil || c.find.RevealChild() {
		return
	}
	last, ok := c.list.LastChild().(*gtk.ListBoxRow)
	if !ok {
		return
	}
	from := hideFrom(last.Index()+1, max(c.from, 1))
	if from > max(c.from, 1) {
		c.hideBefore(from)
	}
}

func (c *Conversation) hideBefore(from int) {
	if c.earlier == nil {
		b := gtk.NewButton()
		b.SetCSSClasses([]string{"pill", "conv-earlier"})
		b.SetHAlign(gtk.AlignCenter)
		b.SetFocusOnClick(false)
		b.ConnectClicked(func() { c.showEarlier(c.from - rowsMore) })
		c.earlier = row(b)
		c.earlierBtn = b
		c.list.Insert(c.earlier, 0)
		from++
	}
	for i := max(c.from, 1); i < from; i++ {
		if r := c.list.RowAtIndex(i); r != nil {
			r.SetVisible(false)
		}
	}
	c.from = from
	c.labelEarlier()
}

const (
	rowsFirst = 30 // of a conversation that was just read: about a screen full
	rowsBatch = 8
)

// ease shows the end of a conversation that was just read, then the rows above it, some at a
// time: GTK takes about 3 ms to lay out a new row, half a second for all of them.
func (c *Conversation) ease() {
	last, ok := c.list.LastChild().(*gtk.ListBoxRow)
	if !ok {
		return
	}
	n := last.Index() + 1
	if c.easing { // again: it goes on to where it was going
		if c.from < n-rowsFirst {
			c.hideBefore(n - rowsFirst)
		}
		return
	}
	target := max(c.from, 1)
	if n-target <= rowsFirst+rowsBatch {
		return
	}
	had := c.earlier != nil
	c.easing = true
	c.hideBefore(n - rowsFirst)
	if !had {
		c.earlier.SetVisible(false) // it would say something for a second only
	}
	after(40, func() bool {
		if c.closed || c.earlier == nil || c.from <= target {
			c.easing = false
			return false
		}
		stick := c.stick
		c.showEarlier(max(c.from-rowsBatch, target))
		if stick { // it stays at the end, also when it wasn't quite there yet
			c.stick, c.fromEnd = true, c.scroll.VAdjustment().PageSize()
		}
		if target == 1 {
			c.earlier.SetVisible(false)
		}
		c.easing = c.from > target
		return c.easing
	})
}

// showEarlier shows the rows from the given one on; what is in view stays there.
func (c *Conversation) showEarlier(from int) {
	from = max(from, 1)
	if c.earlier == nil || from >= c.from {
		return
	}
	adj := c.scroll.VAdjustment()
	c.stick = false
	c.fromEnd = adj.Upper() - adj.Value()
	for i := from; i < c.from; i++ {
		if r := c.list.RowAtIndex(i); r != nil {
			r.SetVisible(!c.messagesOnly || !r.HasCSSClass("conv-tool"))
		}
	}
	c.from = from
	c.labelEarlier()
}

func (c *Conversation) labelEarlier() {
	n := c.from - 1
	c.earlier.SetVisible(n > 0)
	c.earlierBtn.SetLabel(fmt.Sprintf("↑  Show earlier messages (%d)", n))
}

// hiddenRow is the row of a text that would show if the row wasn't one of the hidden older
// ones; 0 for all others.
func (c *Conversation) hiddenRow(l *gtk.Label) int {
	if c.earlier == nil {
		return 0
	}
	for p := l.Parent(); p != nil; p = gtk.BaseWidget(p).Parent() {
		switch p := p.(type) {
		case *gtk.Expander:
			if !p.Expanded() {
				return 0
			}
		case *gtk.ListBoxRow:
			if !c.isEarlier(p) || c.messagesOnly && p.HasCSSClass("conv-tool") {
				return 0
			}
			return p.Index()
		}
	}
	return 0
}

// isEarlier is whether a row is one of the hidden older ones.
func (c *Conversation) isEarlier(r *gtk.ListBoxRow) bool {
	i := r.Index()
	return c.earlier != nil && i > 0 && i < c.from
}
