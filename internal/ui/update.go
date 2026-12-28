package ui

import (
	"os"
	"strings"
	"time"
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

// running says what stops with the app: nothing, if the server runs all the time.
func (a *App) running() string {
	o := a.link.over.Load()
	if o == nil || installed.Load() {
		return ""
	}
	working, counts := 0, map[string]int{}
	for _, s := range o.Sessions {
		if s.Busy || s.Shell {
			working++
		}
		counts["agent"] += len(s.Agents)
		for _, t := range s.Background {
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

// update restarts with the newer version. What runs goes on in the server, also in one that ends with
// the app: that waits a little.
func (w *Window) update() {
	w.app.restart = true
	w.app.Quit()
}
