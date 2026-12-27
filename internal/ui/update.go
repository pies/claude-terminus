package ui

import (
	"iter"
	"os"
	"strings"
	"time"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
)

// The program when it started. (Later, the path of one that was replaced can't be asked for.)
var program, programThen = func() (string, os.FileInfo) {
	path, err := os.Executable()
	if err != nil {
		return "", nil
	}
	st, _ := os.Stat(path)
	return path, st
}()

// watchProgram offers a restart once there is a newer version of the app.
func (a *App) watchProgram() {
	if programThen == nil {
		return
	}
	after(10_000, func() bool {
		st, err := os.Stat(program)
		if err != nil || st.ModTime().Equal(programThen.ModTime()) && st.Size() == programThen.Size() ||
			time.Since(st.ModTime()) < 3*time.Second { // it may still be written
			return true
		}
		a.newer = true
		for _, w := range a.windows {
			w.updateBtn.SetVisible(true)
		}
		return false
	})
}

// Restart is the program to go on with after the end of this one, or "".
func (a *App) Restart() string {
	if a.restart {
		return program
	}
	return ""
}

// running says what would stop with a restart; "" if nothing.
func (a *App) running() string { return runningIn(a.conversations()) }

// runningIn says what runs in these sessions: Claude working, and its background work; "" if
// nothing.
func runningIn(convs iter.Seq[*Conversation]) string {
	working, counts := 0, map[string]int{}
	for c := range convs {
		if c.far != nil {
			continue // it goes on
		}
		if c.Working() {
			working++
		}
		if c.S.Out == nil {
			continue
		}
		counts["agent"] += len(c.S.Agents)
		for _, t := range c.S.Background {
			counts[t.Kind]++
		}
	}
	return runningText(working, counts)
}

// runningText is "Claude works in 2 sessions. 1 agent, 3 shells run in the background."
func runningText(working int, counts map[string]int) string {
	var parts []string
	for _, k := range []string{"agent", "monitor", "shell", "task", "workflow"} {
		if n := counts[k]; n > 0 {
			parts = append(parts, plural(n, k))
		}
	}
	var out []string
	if working > 0 {
		out = append(out, "Claude works in "+plural(working, "session")+".")
	}
	if len(parts) > 0 {
		run := " runs"
		if len(parts) > 1 || !strings.HasPrefix(parts[0], "1 ") {
			run = " run"
		}
		out = append(out, strings.Join(parts, ", ")+run+" in the background.")
	}
	return strings.Join(out, " ")
}

func (a *App) restartNow() {
	a.restart = true
	a.Quit()
}

// showUpdate shows on the windows' buttons whether the restart waits.
func (a *App) showUpdate() {
	for _, w := range a.windows {
		if a.restartWaits {
			w.updateBtn.SetLabel("Restart When Done")
			w.updateBtn.SetTooltipText("Claude Terminus restarts once nothing runs any more. " + a.running())
		} else {
			w.updateBtn.SetLabel("Restart to Update")
			w.updateBtn.SetTooltipText("There is a newer version of Claude Terminus. Every window and tab comes back")
		}
	}
}

// waitToRestart restarts once nothing runs.
func (a *App) waitToRestart() {
	if a.restartWaits {
		return
	}
	a.restartWaits = true
	a.showUpdate()
	after(1000, func() bool {
		switch {
		case !a.restartWaits:
			return false
		case a.running() == "":
			a.restartNow()
			return false
		}
		a.showUpdate()
		return true
	})
}

// update restarts with the newer version, now or once what runs is done. What runs is shown
// as it changes.
func (w *Window) update() {
	a := w.app
	if a.running() == "" {
		a.restartNow()
		return
	}
	d := adw.NewAlertDialog("Restart Claude Terminus?", "")
	open := true
	show := func() bool {
		if open {
			text := a.running()
			if text == "" {
				text = "Nothing runs now."
			}
			d.SetBody(text + "\n\nA restart stops that. Every window and session is opened again.")
		}
		return open
	}
	show()
	after(500, show)
	d.AddResponse("cancel", "Cancel")
	if a.restartWaits {
		d.SetResponseLabel("cancel", "Don't Restart")
	}
	d.AddResponse("now", "Restart Now")
	d.SetResponseAppearance("now", adw.ResponseDestructive)
	d.AddResponse("wait", "Restart When Done")
	d.SetResponseAppearance("wait", adw.ResponseSuggested)
	d.SetDefaultResponse("wait")
	d.SetCloseResponse("close")
	d.ConnectResponse(func(r string) {
		open = false
		switch r {
		case "now":
			a.restartNow()
		case "wait":
			a.waitToRestart()
		case "cancel":
			a.restartWaits = false
			a.showUpdate()
		}
	})
	d.Present(w)
}
