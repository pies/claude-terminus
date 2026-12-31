package server

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"

	"terminus/internal/service"
)

// The notices on this computer's desktop, while no app shows them: over D-Bus, or with osascript on
// a Mac, where they can't be clicked. A computer without a desktop has neither, and shows none.

// AppCommand starts the app on this computer; nil: there is none (terminus-server).
var AppCommand []string

const appID = "local.pies.Terminus" // whose name, icon and settings they have

// onDesktop shows one. gone is closed once it is to go. It gives what the user chose ("default",
// "allow", or "" for nothing) and what a window needs to come to the front. shown is called once it
// is there.
type onDesktop func(n Notice, gone <-chan struct{}, shown func()) (choice, token string, err error)

func (s *Server) showNotices(done <-chan struct{}) { s.showWith(desktopShow, 5*time.Second, done) }

// showWith waits a little with each: an app that starts again, for an update, shows it itself.
func (s *Server) showWith(show onDesktop, wait time.Duration, done <-chan struct{}) {
	var open sync.WaitGroup
	there := map[string]Notice{}
	gone := map[string]chan struct{}{}
	s.notices.follow(done, func(all Notices) error {
		now := map[string]Notice{}
		for _, n := range all.All {
			now[n.ID] = n
		}
		for id, was := range there {
			if n, ok := now[id]; !ok || !n.At.Equal(was.At) {
				close(gone[id])
				delete(gone, id)
				delete(there, id)
			}
		}
		for id, n := range now {
			if _, ok := there[id]; ok || n.Shown || n.Focus != "" && n.Focus != ThisDevice() {
				continue
			}
			g := make(chan struct{})
			there[id], gone[id] = n, g
			open.Add(1)
			go func() {
				defer open.Done()
				select {
				case <-time.After(wait):
				case <-g:
					return
				}
				if s.shows.Load() > 0 { // an app does it
					return
				}
				choice, token, err := show(n, g, func() { s.notices.shown(n.ID) })
				if err != nil {
					slog.Debug("a notification was not shown", "error", err)
				} else {
					s.chosen(n, choice, token)
				}
			}()
		}
		return nil
	})
	for _, g := range gone { // nobody would be there for a click
		close(g)
	}
	open.Wait()
}

// chosen does what the user wants of a notice.
func (s *Server) chosen(n Notice, choice, token string) {
	switch choice {
	case "allow":
		if n.Kind == "foreign" {
			if err := s.lists.allowForeign(n.Key, n.Request); err != nil {
				slog.Warn("a check was not allowed", "error", err)
			}
			return
		}
		if h := s.find(n.Key); h != nil {
			c := &Call{Do: "allow", Request: n.Request}
			h.usedBy(c, ThisDevice())
			if err := h.do(c); err != nil {
				slog.Warn("a permission was not given", "error", err)
			}
		}
	case "default":
		if len(AppCommand) == 0 {
			return
		}
		words := AppCommand
		if n.Session != "" && n.Computer == "" {
			words = append(words[:len(words):len(words)], "--resume", n.Session)
		}
		if n.Task != "" && n.Computer == "" {
			words = append(words[:len(words):len(words)], "--task", n.List+"/"+n.Task)
		}
		cmd := exec.Command(words[0], words[1:]...)
		cmd.Env = append(os.Environ(), service.Environment()...)
		if token != "" {
			cmd.Env = append(cmd.Env, "XDG_ACTIVATION_TOKEN="+token, "DESKTOP_STARTUP_ID="+token)
		}
		if err := startAway(cmd); err != nil {
			slog.Warn("the app did not start", "error", err)
		}
	}
}

// startAway starts a program that goes on when the server ends: in a unit of its own, as systemd
// would otherwise take it for a part of the server.
func startAway(cmd *exec.Cmd) error {
	if run, err := exec.LookPath("systemd-run"); err == nil && os.Getenv("TERMINUS_SERVICE") != "" {
		words := []string{run, "--user", "--collect", "--quiet"}
		for _, kv := range cmd.Env {
			if name, _, _ := strings.Cut(kv, "="); name == "XDG_ACTIVATION_TOKEN" || name == "DESKTOP_STARTUP_ID" {
				words = append(words, "--setenv="+kv)
			}
		}
		away := exec.Command(run, append(append(words[1:], "--"), cmd.Args...)...)
		away.Env = cmd.Env
		return away.Run()
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

func (n Notice) heading() string {
	if n.Computer != "" {
		return n.Title + " (" + n.Computer + ")"
	}
	return n.Title
}

func desktopShow(n Notice, gone <-chan struct{}, shown func()) (choice, token string, err error) {
	if runtime.GOOS == "darwin" {
		quote := func(s string) string { return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"` }
		err := exec.Command("osascript", "-e", "display notification "+quote(n.Body)+" with title "+quote(n.heading())).Run()
		if err == nil {
			shown()
		}
		return "", "", err
	}
	bus, err := desktopBus()
	if err != nil {
		return "", "", err
	}
	defer bus.Close() // which also takes it away, in GNOME
	return busShow(bus, n, gone, shown)
}

// desktopBus connects to the D-Bus of the user's desktop.
func desktopBus() (*dbus.Conn, error) {
	address := os.Getenv("DBUS_SESSION_BUS_ADDRESS")
	for _, line := range service.Environment() {
		if value, ok := strings.CutPrefix(line, "DBUS_SESSION_BUS_ADDRESS="); ok {
			address = value
		}
	}
	if address == "" {
		return nil, errors.New("there is no desktop")
	}
	return dbus.Connect(address)
}

const (
	busNotices = "org.freedesktop.Notifications"
	busPath    = dbus.ObjectPath("/org/freedesktop/Notifications")
)

func busShow(bus *dbus.Conn, n Notice, gone <-chan struct{}, shown func()) (choice, token string, err error) {
	if err := bus.AddMatchSignal(dbus.WithMatchInterface(busNotices), dbus.WithMatchObjectPath(busPath)); err != nil {
		return "", "", err
	}
	signals := make(chan *dbus.Signal, 32)
	bus.Signal(signals)
	hints := map[string]dbus.Variant{"desktop-entry": dbus.MakeVariant(appID)}
	if n.Urgent {
		hints["urgency"] = dbus.MakeVariant(byte(2)) // stays until it's answered
	}
	buttons := []string{}
	if len(AppCommand) > 0 {
		buttons = append(buttons, "default", "Open")
	}
	if n.Request != "" && n.Computer == "" && n.Kind != "join" {
		buttons = append(buttons, "allow", "Allow")
	}
	escape := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace // the body can have marks
	desktop := bus.Object(busNotices, busPath)
	var id uint32
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err = desktop.CallWithContext(ctx, busNotices+".Notify", 0,
		"Terminus", uint32(0), appID, n.heading(), escape(n.Body), buttons, hints, int32(-1)).Store(&id)
	if err != nil {
		return "", "", err
	}
	shown()
	for {
		select {
		case <-gone:
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			return "", "", desktop.CallWithContext(ctx, busNotices+".CloseNotification", 0, id).Err
		case signal, ok := <-signals:
			if !ok {
				return "", "", errors.New("the desktop went away")
			}
			if len(signal.Body) < 2 || signal.Body[0] != id {
				continue
			}
			word, _ := signal.Body[1].(string)
			switch strings.TrimPrefix(signal.Name, busNotices+".") {
			case "ActivationToken": // comes before the action
				token = word
			case "ActionInvoked":
				return word, token, nil
			case "NotificationClosed":
				return "", "", nil
			}
		}
	}
}
