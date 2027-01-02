package ui

import (
	"cmp"
	"strings"
	"time"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"terminus/internal/server"
)

// After an update the server of before runs on until no session works (link.renew). Until then
// what is new may not work, or not be kept: a button in the header says so, and what it waits for.

const oldServerShows = 75 * time.Second // most make way by themselves before that

func (a *App) watchServer() {
	after(5_000, func() bool {
		l := &a.link
		l.mu.Lock()
		old := !l.older.IsZero() && time.Since(l.older) > oldServerShows
		l.mu.Unlock()
		for _, w := range a.windows {
			if w.serverBtn.Visible() != old {
				w.serverBtn.SetVisible(old)
			}
		}
		return true
	})
}

func (w *Window) newServerButton() *gtk.MenuButton {
	b := gtk.NewMenuButton()
	b.SetLabel("Server Update Waits")
	b.SetTooltipText("The server is still the version of before: what is new may not work yet")
	b.SetVisible(false)
	b.SetCreatePopupFunc(func(*gtk.MenuButton) { b.SetPopover(w.serverPopover()) })
	return b
}

// holdUp are the sessions that the server waits for.
func holdUp(o *server.Overview) (out []*server.State) {
	if o == nil {
		return nil
	}
	for _, s := range o.Sessions {
		if s.Busy || s.Shell || s.Waiting != "" || len(s.Background)+len(s.Agents) > 0 {
			out = append(out, s)
		}
	}
	return out
}

// holdsBy says what a session does that the server waits for.
func holdsBy(s *server.State) string {
	switch {
	case s.Waiting != "":
		return "Waits for you"
	case s.Busy:
		return "Works"
	case s.Shell:
		return "Runs a command"
	}
	counts := map[string]int{"agent": len(s.Agents)}
	for _, t := range s.Background {
		counts[t.Kind]++
	}
	return strings.TrimSuffix(runningText(0, counts), ".")
}

func (w *Window) serverPopover() *gtk.Popover {
	pop, box := gtk.NewPopover(), vbox(8)
	pop.ConnectClosed(w.refocus)
	for _, m := range []func(int){box.SetMarginTop, box.SetMarginBottom, box.SetMarginStart, box.SetMarginEnd} {
		m(8)
	}
	pop.SetChild(box)
	box.Append(label("The Server Is Still the Old Version", "heading"))
	say := func(text string) {
		l := wrapped(text)
		l.SetMaxWidthChars(44)
		box.Append(l)
	}
	hold := holdUp(w.app.link.over.Load())
	if len(hold) == 0 {
		say("It restarts by itself within a minute or so: no session works now.")
	} else {
		say("What is new may not work, or not be kept, until it restarts. It does that by itself once these sessions are done:")
		list := vbox(0)
		for _, s := range hold {
			line := hbox(12)
			name := label(short(cmp.Or(s.Title, "New session"), 40))
			name.SetHExpand(true)
			name.SetXAlign(0)
			line.Append(name)
			line.Append(label(holdsBy(s), "dim-label", "caption"))
			b := gtk.NewButton()
			b.AddCSSClass("flat")
			b.SetChild(line)
			c := w.app.session(s.ID)
			b.SetSensitive(c != nil) // else it is open on another device only
			b.ConnectClicked(func() {
				pop.Popdown()
				if c.pane != nil {
					w.app.focus(c)
				}
			})
			list.Append(b)
		}
		box.Append(list)
	}
	now := gtk.NewButtonWithLabel("Restart It Now")
	if len(hold) > 0 {
		now.SetLabel("Restart It Now…")
	}
	now.SetHAlign(gtk.AlignStart)
	now.ConnectClicked(func() {
		pop.Popdown()
		after(150, func() bool { w.restartServer(); return false }) // once the focus is back from it
	})
	box.Append(now)
	return pop
}

// restartServer does it at once, after a question if that stops something.
func (w *Window) restartServer() {
	n := len(holdUp(w.app.link.over.Load()))
	if n == 0 {
		w.endServer()
		return
	}
	text := "A session stops in the middle of its work. Its conversation is kept: write “continue” in it, and it goes on."
	if n > 1 {
		text = plural(n, "session") + " stop in the middle of their work. Their conversations are kept: write “continue” in each, and it goes on."
	}
	d := adw.NewAlertDialog("Restart the Server Now?", text)
	d.AddResponse("cancel", "Wait")
	d.AddResponse("restart", "Restart Now")
	d.SetResponseAppearance("restart", adw.ResponseDestructive)
	d.SetDefaultResponse("cancel")
	d.SetCloseResponse("cancel")
	d.ConnectResponse(func(r string) {
		if r == "restart" {
			w.endServer()
		}
		w.refocus()
	})
	d.Present(w)
}

// endServer ends the old one; the connection is lost then, and made again with the new one.
func (w *Window) endServer() {
	l := &w.app.link
	l.mu.Lock()
	k, old := l.client, !l.older.IsZero()
	l.mu.Unlock()
	if k == nil || !old { // it has made way meanwhile
		return
	}
	go func() {
		if err := k.End(); err != nil {
			idle(func() { w.say("The Server Did Not Restart", err.Error()) })
		}
	}()
}
