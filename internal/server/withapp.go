package server

import (
	"log/slog"
	"os"
	"sync"
	"time"
)

// A server that the desktop app started, on a computer where none is installed to run all the time,
// ends with the app: a little later, as an app that updates itself is soon back.

const (
	envWithApp = "TERMINUS_WITH_APP" // this server is one
	appGone    = 15 * time.Second
)

type withApp struct {
	mu    sync.Mutex
	on    bool
	apps  map[*conn]bool // of this computer, connected
	wait  time.Duration
	timer *time.Timer
	end   func()
}

// startWithApp is for the start of the program. What says so is not for the programs it starts.
func (s *Server) startWithApp() {
	on := os.Getenv(envWithApp) != ""
	os.Unsetenv(envWithApp)
	s.withApp.set(nil, on)
}

// set says whether the server goes with the app. k is the app that says it, nil for none.
func (w *withApp) set(k *conn, on bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.on = on
	if k != nil {
		w.apps[k] = true
	}
	w.look()
}

func (w *withApp) gone(k *conn) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.apps[k] {
		delete(w.apps, k)
		w.look()
	}
}

// look is called with mu held.
func (w *withApp) look() {
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	if !w.on || len(w.apps) > 0 {
		return
	}
	w.timer = time.AfterFunc(w.wait, func() {
		w.mu.Lock()
		over := w.on && len(w.apps) == 0
		w.mu.Unlock()
		if over {
			slog.Info("the app is gone: the server ends with it")
			w.end()
		}
	})
}

func (w *withApp) is() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.on
}
