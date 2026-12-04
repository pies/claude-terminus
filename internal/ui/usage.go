package ui

import (
	"fmt"
	"math"
	"time"

	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"claude-terminus/internal/claude"
)

const (
	usageEvery = 15 * time.Second // looks at what the top bar extension wrote
	usageAsk   = 5 * time.Minute  // asks Claude's API, if that is old
)

// usage is an account's limits as they were read last.
type usage struct {
	limits  []claude.Limit
	err     error
	asked   time.Time
	reading bool
}

// readUsage reads the limits of the accounts in use, now and then.
func (a *App) readUsage() {
	for _, w := range a.windows {
		w.showUsage()
	}
	glib.TimeoutAdd(uint(usageEvery/time.Millisecond), func() bool {
		for _, w := range a.windows {
			a.usageOf(w.usageAccount())
		}
		return true
	})
}

// usageOf is what is known now; it is read again for the next time.
func (a *App) usageOf(account string) *usage {
	u := a.usage[account]
	if u == nil {
		u = &usage{}
		a.usage[account] = u
	}
	if u.reading {
		return u
	}
	u.reading = true
	ask := time.Since(u.asked) > usageAsk
	go func() {
		limits, err := claude.UsageLimits(account, ask)
		glib.IdleAdd(func() {
			u.reading = false
			if ask {
				u.asked = time.Now()
			}
			if limits == nil && err == nil {
				return // nothing new
			}
			if u.err = err; err == nil {
				u.limits = limits
			}
			for _, w := range a.windows {
				w.showUsage()
			}
		})
	}()
	return u
}

// usageAccount is the current tab's.
func (w *Window) usageAccount() string {
	switch t := w.tab().(type) {
	case *Conversation:
		return t.Account
	case *fileView:
		if t.from != nil {
			return t.from.Account
		}
	}
	return w.Account()
}

func (w *Window) newUsageButton() *gtk.MenuButton {
	b := gtk.NewMenuButton()
	b.AddCSSClass("flat")
	b.SetTooltipText("Claude usage limits")
	b.SetVisible(false)
	b.SetCreatePopupFunc(func(*gtk.MenuButton) { b.SetPopover(w.usagePopover()) })
	return b
}

func (w *Window) showUsage() {
	u := w.app.usage[w.usageAccount()]
	if u == nil {
		u = w.app.usageOf(w.usageAccount())
	}
	text, level := claude.UsageText(u.limits, time.Now())
	if text == "" && u.err != nil {
		text, level = "⚠", "warning"
	}
	w.usageBtn.SetLabel(text)
	w.usageBtn.SetVisible(text != "")
	css := []string{"flat"}
	if level != "" {
		css = append(css, level)
	}
	w.usageBtn.SetCSSClasses(css)
}

func (w *Window) usagePopover() *gtk.Popover {
	box, pop := vbox(10), gtk.NewPopover()
	box.SetSizeRequest(240, -1)
	box.SetMarginTop(6)
	box.SetMarginBottom(6)
	box.SetMarginStart(6)
	box.SetMarginEnd(6)
	account, now := w.usageAccount(), time.Now()
	u := w.app.usageOf(account)
	if len(claude.Accounts()) > 0 {
		box.Append(label(claude.AccountLabel(account), "caption", "dim-label"))
	}
	if u.err != nil {
		l := wrapped("Can't read the usage: "+u.err.Error(), "warning")
		l.SetMaxWidthChars(30)
		box.Append(l)
	}
	for _, l := range u.limits {
		part, top := vbox(3), hbox(6)
		name := label(l.Name(), "heading")
		name.SetHExpand(true)
		top.Append(name)
		top.Append(label(fmt.Sprintf("%.0f%%", l.Percent), "heading"))
		part.Append(top)
		bar := gtk.NewLevelBarForInterval(0, 100)
		for _, o := range []string{gtk.LEVEL_BAR_OFFSET_LOW, gtk.LEVEL_BAR_OFFSET_HIGH, gtk.LEVEL_BAR_OFFSET_FULL} {
			bar.RemoveOffsetValue(o)
		}
		bar.SetValue(min(100, l.Percent))
		bar.SetMarginTop(2)
		bar.SetMarginBottom(2)
		over := gtk.NewOverlay()
		over.SetChild(bar)
		if pace := l.Elapsed(now); pace >= 0 {
			// The tick is where even use would be now.
			tick := hbox(0, "usage-tick")
			tick.SetCanTarget(false)
			over.AddOverlay(tick)
			over.ConnectGetChildPosition(func(gtk.Widgetter) (*gdk.Rectangle, bool) {
				r := gdk.NewRectangle(max(0, int(math.Round(float64(over.Width())*pace/100))-1), 0, 2, over.Height())
				return &r, true
			})
			over.SetTooltipText("The line is where even use until the reset would be now")
		}
		part.Append(over)
		if !l.Resets.IsZero() {
			part.Append(label("Resets in "+claude.Duration(l.Resets.Sub(now)), "caption", "dim-label"))
		}
		box.Append(part)
	}
	pop.SetChild(box)
	pop.ConnectClosed(w.refocus)
	return pop
}
