package ui

import (
	"cmp"
	"log/slog"
	"strings"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"claude-terminus/internal/server"
)

// Claude Code's updates: the servers look for them and install them (internal/server/claudecode.go).
// The header has one button for this computer and those behind its server.

type claudeUpdate struct {
	all     []server.ClaudeCode // what the server says
	told    string              // the version a toast told of
	running bool                // this app has them updated
}

// getClaude has a new connection's server say what there is, and from then on what changes.
func (l *link) getClaude() {
	l.mu.Lock()
	k := l.client
	l.mu.Unlock()
	if k == nil || !k.Updates {
		return
	}
	if _, err := k.Call(server.Call{Do: "claude"}); err != nil {
		slog.Warn("no news of Claude Code from the server", "error", err)
	}
}

func (a *App) takeClaude(all []server.ClaudeCode) {
	if a.frozen {
		return
	}
	u := &a.claude
	u.all = all
	a.showClaudeUpdate()
	out := u.out()
	if out == "" || out == u.told || u.busy() {
		return
	}
	if w := a.active(); w != nil {
		u.told = out
		t := adw.NewToast("Claude Code " + out + " is out")
		t.SetButtonLabel("Update")
		t.SetTimeout(15)
		t.ConnectButtonClicked(func() { a.updateClaude(w) })
		w.toasts.AddToast(t)
	}
}

// out is the newer version that a computer doesn't have yet; "": none.
func (u *claudeUpdate) out() string {
	for _, c := range u.all {
		if c.Out != "" {
			return c.Out
		}
	}
	return ""
}

func (u *claudeUpdate) busy() bool {
	for _, c := range u.all {
		if c.Updating {
			return true
		}
	}
	return u.running
}

// says is the button's label and tooltip; no label: there is nothing to do.
func (u *claudeUpdate) says() (label, tip string) {
	var have, old []string
	sessions := 0
	for _, c := range u.all {
		name := cmp.Or(c.Computer, "this computer")
		if c.Out != "" {
			have = append(have, name+" has "+c.Have)
		}
		if c.Old > 0 {
			sessions += c.Old
			old = append(old, name+" has Claude Code "+c.Have+" now")
		}
	}
	switch {
	case u.busy():
		return "Updating Claude Code…", ""
	case len(have) > 0:
		return "Update Claude Code", "Claude Code " + u.out() + " is out; " + strings.Join(have, ", ") +
			". Sessions are reloaded to use the new one, once Claude is done in them"
	case sessions > 0:
		return "Claude Code was updated", capital(strings.Join(old, ", ")) + ". Click to reload what still runs the one before (" +
			plural(sessions, "session") + "), once Claude is done there"
	}
	return "", ""
}

func (w *Window) newClaudeButton() *gtk.Button {
	b := gtk.NewButtonWithLabel("Update Claude Code")
	b.SetVisible(false)
	b.ConnectClicked(func() { w.app.updateClaude(w) })
	return b
}

func (a *App) showClaudeUpdate() {
	label, tip := a.claude.says()
	for _, w := range a.windows {
		b := w.claudeBtn
		b.SetVisible(label != "")
		if label != "" {
			b.SetLabel(label)
			b.SetTooltipText(tip)
			b.SetSensitive(!a.claude.busy())
		}
	}
}

// updateClaude installs the newer Claude Code on each computer that lacks it, and says how it went.
// If all have it, the sessions that run the one before are started again.
func (a *App) updateClaude(w *Window) {
	u := &a.claude
	if u.busy() {
		return
	}
	do, on := "claude-update", []string{}
	for _, c := range u.all {
		if c.Out != "" {
			on = append(on, c.Computer)
		}
	}
	if len(on) == 0 {
		do = "claude-renew"
		for _, c := range u.all {
			if c.Old > 0 {
				on = append(on, c.Computer)
			}
		}
	}
	u.running = len(on) > 0
	a.showClaudeUpdate()
	left := len(on)
	for _, name := range on {
		go func() {
			r, err := a.link.ask(server.Call{Do: do, Text: name})
			idle(func() {
				if left--; left == 0 {
					u.running = false
				}
				a.showClaudeUpdate()
				where := ""
				if name != "" {
					where = " on " + name
				}
				if err != nil {
					d := adw.NewAlertDialog("Claude Code Wasn't Updated"+where, err.Error())
					d.AddResponse("ok", "OK")
					d.Present(w)
					return
				}
				text := r.Text
				if name != "" {
					text = name + ": " + text
				}
				t := adw.NewToast(text)
				t.SetTimeout(15)
				w.toasts.AddToast(t)
			})
		}()
	}
}
