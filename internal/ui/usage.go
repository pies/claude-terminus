package ui

import (
	"fmt"
	"math"
	"reflect"
	"time"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"terminus/internal/claude"
	"terminus/internal/server"
)

// usage is an account's limits as Claude Code last reported them (with each answer).
type usage struct {
	claude.UsageState
}

// readUsage shows the limits kept from before.
func (a *App) readUsage() {
	for _, w := range a.windows {
		w.showUsage()
	}
}

// usageOf is what is known for the account.
func (a *App) usageOf(account string) *usage {
	u := a.usage[account]
	if u == nil {
		u = &usage{claude.ReadUsage(account)}
		a.usage[account] = u
	}
	return u
}

// usageIn is for a new overview of this computer's server: an account's limits may have changed.
func (l *link) usageIn(before, now *server.Overview) {
	if l.way != nil || before != nil && reflect.DeepEqual(before.Limits, now.Limits) || len(now.Limits) == 0 {
		return
	}
	idle(func() {
		clear(theApp.usage) // the server has saved them
		theApp.readUsage()
	})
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
	u := w.app.usageOf(w.usageAccount())
	text, level := claude.UsageText(u.Limits, time.Now())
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
	delete(w.app.usage, account) // the same numbers may have been reported again since
	u := w.app.usageOf(account)
	if len(claude.Accounts()) > 0 {
		box.Append(label(claude.AccountLabel(account), "caption", "dim-label"))
	}
	if !u.At.IsZero() {
		l := wrapped("As Claude Code reported it "+claude.Duration(now.Sub(u.At))+" ago, with an answer.", "dim-label", "caption")
		l.SetMaxWidthChars(30)
		box.Append(l)
	}
	for _, l := range u.Limits {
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
