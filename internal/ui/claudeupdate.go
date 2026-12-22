package ui

import (
	"fmt"
	"strings"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"claude-terminus/internal/claude"
)

// claudeUpdate is what the app knows of Claude Code's versions.
type claudeUpdate struct {
	have, out string // installed; newer one out ("" if none)
	told      string // the version a toast told of
	running   bool   // "claude update" runs
	checking  bool
	path, now string // the installed program, and which one it is (claude.ProgramNow)
}

// watchClaude looks for a newer Claude Code soon after the start and every 6 hours, and more
// often whether it was updated outside the app: Claude Code also does that by itself.
func (a *App) watchClaude() {
	after(5_000, func() bool { a.checkClaude(); return false })
	after(6*60*60*1000, func() bool { a.checkClaude(); return true })
	after(10_000, func() bool {
		u := &a.claude
		if now := claude.ProgramNow(u.path); now != "" && now != u.now {
			a.checkClaude()
		} else {
			a.showClaudeUpdate() // sessions may have been reloaded or closed
		}
		return true
	})
}

func (a *App) checkClaude() {
	u := &a.claude
	if u.checking || u.running {
		return
	}
	u.checking = true
	go func() {
		path := claude.Program()
		now := claude.ProgramNow(path)
		have := claude.Version()
		latest, err := claude.LatestVersion(claude.UpdateChannel())
		idle(func() {
			u.checking = false
			if have == "" || u.running {
				return // no Claude Code (the setup check says so)
			}
			u.have, u.path, u.now = have, path, now
			for c := range a.conversations() {
				if c.program == "" { // started before the path was known
					c.program = now
				}
			}
			if err == nil {
				u.out = latest
			} // else offline: what was out still is
			if !newer(u.out, have) {
				u.out = ""
			}
			a.showClaudeUpdate()
			if u.out != "" && u.out != u.told {
				u.told = u.out
				if w := a.active(); w != nil {
					t := adw.NewToast("Claude Code " + u.out + " is out")
					t.SetButtonLabel("Update")
					t.SetTimeout(15)
					t.ConnectButtonClicked(func() { a.updateClaude(w) })
					w.toasts.AddToast(t)
				}
			}
		})
	}()
}

// newClaudeButton is the header's button for Claude Code's updates: it installs a newer one, or
// reloads the sessions that still run the one from before an update.
func (w *Window) newClaudeButton() *gtk.Button {
	b := gtk.NewButtonWithLabel("Update Claude Code")
	b.ConnectClicked(func() {
		a := w.app
		if a.claude.out != "" {
			a.updateClaude(w)
			return
		}
		t := adw.NewToast(a.renewSessions(false))
		t.SetTimeout(10)
		w.toasts.AddToast(t)
		a.showClaudeUpdate()
	})
	return b
}

// outdated is whether the session runs a Claude Code from before an update, and nothing is to
// reload it yet.
func (c *Conversation) outdated() bool {
	now := theApp.claude.now
	return c.proc != nil && !c.stale && now != "" && c.program != "" && c.program != now
}

// showClaudeUpdate shows on the windows' buttons whether there is a newer Claude Code, or one
// that some sessions don't use yet.
func (a *App) showClaudeUpdate() {
	u := &a.claude
	old := 0
	for c := range a.conversations() {
		if c.outdated() {
			old++
		}
	}
	for _, w := range a.windows {
		b := w.claudeBtn
		b.SetVisible(u.out != "" || u.running || old > 0)
		b.SetSensitive(!u.running)
		switch {
		case u.running:
			b.SetLabel("Updating Claude Code…")
			b.SetTooltipText("")
		case u.out != "":
			b.SetLabel("Update Claude Code")
			b.SetTooltipText("Claude Code " + u.out + " is out; this computer has " + u.have +
				". Sessions are reloaded to use the new one, once Claude is done in them")
		default:
			b.SetLabel("Claude Code was updated")
			b.SetTooltipText("This computer has Claude Code " + u.have + " now. Click to reload what still runs the one before (" +
				plural(old, "session") + "), once Claude is done there")
		}
	}
}

// updateClaude installs the newer Claude Code, and says how it went.
func (a *App) updateClaude(w *Window) {
	u := &a.claude
	if u.running {
		return
	}
	u.running = true
	a.showClaudeUpdate()
	go func() {
		out, err := claude.Update()
		have := claude.Version()
		idle(func() {
			u.running = false
			if err == nil && have != "" && !newer(u.out, have) {
				u.have, u.out = have, ""
				a.showClaudeUpdate()
				t := adw.NewToast("Claude Code is now " + have + ". " + a.renewSessions(true))
				t.SetTimeout(15)
				w.toasts.AddToast(t)
				return
			}
			a.showClaudeUpdate()
			text := lastLines(out, 12)
			if err != nil && text == "" {
				text = err.Error()
			}
			d := adw.NewAlertDialog("Claude Code Wasn't Updated", text)
			d.AddResponse("ok", "OK")
			d.Present(w)
		})
	}()
}

// renewSessions starts Claude Code again in the sessions it runs in, so they go on with the new
// version: at once where that cuts nothing off, else once Claude is done. all is false for only
// those known to run an older one. It says how many.
func (a *App) renewSessions(all bool) string {
	now, later := 0, 0
	for c := range a.conversations() {
		if c.proc == nil || !all && !c.outdated() {
			continue // it starts with the new one when it is used, or has it
		}
		if c.inUse() {
			later++
		} else {
			now++
		}
		c.stale = true
		c.renew()
	}
	switch {
	case now+later == 0:
		return "Sessions use the new version from their next prompt"
	case later == 0:
		return "Sessions were reloaded to use the new version"
	case now == 0:
		return "Sessions reload to use the new version once Claude is done in them"
	}
	return fmt.Sprintf("%s reloaded to use the new version, %d more once Claude is done", plural(now, "session"), later)
}

// lastLines is the end of a text: at most n lines.
func lastLines(text string, n int) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
