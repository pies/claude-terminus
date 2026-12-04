package ui

import (
	"fmt"
	"os"
	"time"

	"github.com/diamondburned/gotk4/pkg/core/glib"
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
	glib.TimeoutAdd(10_000, func() bool {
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

func (w *Window) update() {
	again := func(yes bool) {
		if yes {
			w.app.restart = true
			w.app.Quit()
		}
	}
	working := 0
	for c := range w.app.conversations() {
		if c.Working() {
			working++
		}
	}
	if working == 0 {
		again(true)
		return
	}
	tabs := "a tab"
	if working > 1 {
		tabs = fmt.Sprintf("%d tabs", working)
	}
	w.ask("Restart Claude Terminus?", "Claude still works in "+tabs+". That stops; every session is opened again.", "Restart", again)
}
