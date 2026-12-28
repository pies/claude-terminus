package ui

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/server"
	"claude-terminus/internal/service"
)

// This computer's server runs all the time, before the app and before anyone logs in, if it is
// installed as a service of systemd (internal/service), the one that terminus-server install makes
// too. Else one runs as long as the app does. A start of the app that finds none asks which it
// should be; what needs the server waits for the answer.

var (
	bootMu    sync.Mutex
	installed atomic.Bool           // the server runs all the time
	chosen    = make(chan struct{}) // closed once the app may start the server
	choose    = sync.OnceFunc(func() { close(chosen) })
)

// canInstall: not on a Mac, where the app's server is still untried as a service, and not for tests
// (another state folder, or a program of another name): there is one service per user.
func canInstall() bool {
	if os.Getenv("TERMINUS_TEST_INSTALL") != "" { // with a systemctl of the test's own
		return true
	}
	exe, err := os.Executable()
	return err == nil && filepath.Base(exe) == "claude-terminus" && runtime.GOOS == "linux" && claude.StateHome() == filepath.Join(claude.Home, ".local", "state")
}

// findServer is for the start of the app.
func (a *App) findServer() {
	is := canInstall() && service.On()
	installed.Store(is) // the server is told this once there is a connection
	if server.Running() || !canInstall() {
		choose()
	}
	if is {
		if err := install(); err != nil { // it is as this version wants it
			slog.Warn("the server's service", "error", err)
		}
		choose()
		return
	}
	select {
	case <-chosen:
	default:
		idle(a.askServer)
	}
}

func (a *App) askServer() {
	w := a.active()
	if w == nil {
		choose()
		return
	}
	d := adw.NewAlertDialog("Start the Server?", "Claude's sessions, To Do and New run in a server on this computer. None is running.\n\n"+
		"Installed, it starts with the computer. Claude goes on when you close the app, and your other devices can connect at any time. No administrator is needed.\n\n"+
		"Started for now, it ends when you close the app, and stops what Claude is doing.")
	d.SetPreferWideLayout(true)
	d.AddResponse("now", "Start for Now")
	d.AddResponse("install", "Install and Start")
	d.SetResponseAppearance("install", adw.ResponseSuggested)
	d.SetDefaultResponse("install")
	d.SetCloseResponse("now")
	d.ConnectResponse(func(r string) {
		if r != "install" {
			choose()
			return
		}
		go func() {
			err := install()
			idle(func() { a.installDone(err, choose) })
		}()
	})
	d.Present(w)
}

// installDone says how it went, and what to do if it went wrong. then is called once the user has
// decided to go on.
func (a *App) installDone(err error, then func()) {
	w := a.active()
	var late *lingerError
	switch {
	case w == nil:
		then()
	case err == nil:
		w.toasts.AddToast(adw.NewToast("The server is installed, and starts with the computer"))
		then()
	case errors.As(err, &late):
		name := "$USER"
		if u, err := user.Current(); err == nil {
			name = u.Username
		}
		w.say("The Server Starts When You Log In", "It is installed. To have it start with the computer, before you log in, run this in a terminal:\n\nsudo loginctl enable-linger "+name+"\n\n"+late.Error())
		then()
	default:
		d := adw.NewAlertDialog("The Server Wasn't Installed", err.Error()+"\n\nIt needs systemd with services for users: “systemctl --user status” in a terminal says whether that works. The server can run without it, for as long as the app does.")
		d.AddResponse("now", "Go On Without")
		d.AddResponse("again", "Try Again")
		d.SetDefaultResponse("again")
		d.SetCloseResponse("now")
		d.ConnectResponse(func(r string) {
			if r != "again" {
				then()
				return
			}
			go func() {
				err := install()
				idle(func() { a.installDone(err, then) })
			}()
		})
		d.Present(w)
	}
}

// lingerError: the server is installed, but starts only when the user logs in.
type lingerError struct{ error }

// install has the server start with the computer. Whether the network can reach it is another
// matter: without that, only this user's programs can, by its socket.
func install() error {
	bootMu.Lock()
	defer bootMu.Unlock()
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := service.Ready(); err != nil {
		return err
	}
	if !service.Standalone() { // that one keeps itself
		if err := service.Write(exe); err != nil {
			return err
		}
	}
	if err := service.Start(false); err != nil {
		return err
	}
	installed.Store(true)
	if !service.Lingers() {
		if err := service.Linger(true); err != nil {
			return &lingerError{err}
		}
	}
	return nil
}

func uninstall() error {
	bootMu.Lock()
	defer bootMu.Unlock()
	if service.Standalone() {
		return errors.New("It was installed with terminus-server. In a terminal: terminus-server uninstall")
	}
	if err := service.Remove(false); err != nil {
		return err
	}
	installed.Store(false)
	return nil
}

// handOver is for after a change: the server that runs is to go with the app, or not. One that the
// app started makes way for the service, unless Claude works: then that comes the next time.
func (l *link) handOver() {
	l.tellWithApp()
	if installed.Load() && !service.Runs() {
		if k, err := l.to(); err == nil {
			k.Call(server.Call{Do: "retire", Now: true})
		}
	}
}

func (l *link) tellWithApp() {
	if err := l.tell(server.Call{Do: "with-app", Now: !installed.Load()}); err != nil {
		slog.Debug("the server doesn't know whether it goes with the app", "error", err)
	}
}

// installRow is the switch in the Preferences; nil: it can't be installed here.
func (a *App) installRow() *adw.SwitchRow {
	if !canInstall() {
		return nil
	}
	row := adw.NewSwitchRow()
	row.SetTitle("Run all the time")
	row.SetSubtitle("It starts with the computer, and Claude goes on when you close the app. Else it ends with the app")
	row.SetActive(installed.Load())
	setting := false
	onProperty(row, "active", func() {
		if setting {
			return
		}
		on := row.Active()
		row.SetSensitive(false)
		go func() {
			do := uninstall
			if on {
				do = install
			}
			err := do()
			a.link.handOver()
			idle(func() {
				setting = true
				row.SetActive(installed.Load())
				setting = false
				row.SetSensitive(true)
				if on {
					a.installDone(err, func() {})
				} else if w := a.active(); err != nil && w != nil {
					w.say("The Server Wasn't Changed", err.Error())
				}
			})
		}()
	})
	return row
}

// startServer starts this computer's server: the service if there is one, else one for as long as
// the app runs. Tests have their own: this program is not the app there.
var startServer = func() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if canInstall() && service.On() {
		if err = service.Begin(); err == nil {
			return nil
		}
		slog.Warn("the service did not start", "error", err)
	}
	if err := server.Launch([]string{exe, "serve"}, filepath.Join(claude.StateHome(), "claude-terminus", "server.log")); err != nil {
		return fmt.Errorf("the server did not start: %w", err)
	}
	return nil
}
