package ui

import (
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
}

// watchClaude looks for a newer Claude Code soon after the start and every 6 hours.
func (a *App) watchClaude() {
	after(5_000, func() bool { a.checkClaude(); return false })
	after(6*60*60*1000, func() bool { a.checkClaude(); return true })
}

func (a *App) checkClaude() {
	go func() {
		have := claude.Version()
		latest, err := claude.LatestVersion(claude.UpdateChannel())
		idle(func() {
			u := &a.claude
			if have == "" || err != nil || u.running {
				return // offline, or no Claude Code (the setup check says so)
			}
			u.have, u.out = have, ""
			if newer(latest, have) {
				u.out = latest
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

// newClaudeButton is the header's button that updates Claude Code, shown when there is a newer one.
func (w *Window) newClaudeButton() *gtk.Button {
	b := gtk.NewButtonWithLabel("Update Claude Code")
	b.ConnectClicked(func() { w.app.updateClaude(w) })
	return b
}

// showClaudeUpdate shows on the windows' buttons whether there is a newer Claude Code.
func (a *App) showClaudeUpdate() {
	u := &a.claude
	for _, w := range a.windows {
		b := w.claudeBtn
		b.SetVisible(u.out != "" || u.running)
		b.SetSensitive(!u.running)
		if u.running {
			b.SetLabel("Updating Claude Code…")
			b.SetTooltipText("")
		} else {
			b.SetLabel("Update Claude Code")
			b.SetTooltipText("Claude Code " + u.out + " is out; this computer has " + u.have +
				". Running sessions go on with the old one until they are reloaded")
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
				t := adw.NewToast("Claude Code is now " + have + ". New sessions use it; reload one (Ctrl+Shift+R) to move it over")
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

// lastLines is the end of a text: at most n lines.
func lastLines(text string, n int) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
