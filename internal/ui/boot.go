package ui

import (
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/server"
	"claude-terminus/internal/service"
)

// This computer's server starts with the computer, before the app and before anyone logs in: as a service of systemd (internal/service), the one that
// terminus-server install makes too. The app then has the service started when it needs the server.

var (
	bootMu   sync.Mutex
	bootFail atomic.Pointer[string] // why it can't be; nil: not known yet; "": it does
)

// canBoot: not on a Mac, where the app's server is still untried as a service, and not for tests
// (another state folder, or a program of another name): there is one service per user.
func canBoot() bool {
	exe, err := os.Executable()
	return err == nil && filepath.Base(exe) == "claude-terminus" && runtime.GOOS == "linux" && claude.StateHome() == filepath.Join(claude.Home, ".local", "state")
}

// matchBoot has the server start with the computer. Whether the network can reach it is another
// matter: without that, only this user's programs can, by its socket. A server that runs goes on: the
// service takes over the next time one starts.
func matchBoot() {
	if !canBoot() {
		return
	}
	bootMu.Lock()
	defer bootMu.Unlock()
	exe, err := os.Executable()
	if err != nil {
		return
	}
	if err = service.Ready(); err == nil {
		err = setBoot(exe)
	}
	why := ""
	if err != nil {
		slog.Warn("the server does not start with the computer", "error", err)
		why = err.Error()
	}
	bootFail.Store(&why)
}

func setBoot(exe string) error {
	if !service.Standalone() { // that one keeps itself
		if err := service.Write(exe); err != nil {
			return err
		}
	}
	if err := service.Start(false); err != nil {
		return err
	}
	if service.Lingers() {
		return nil
	}
	return service.Linger(true)
}

// bootText is what the Preferences say of it.
func bootText() string {
	why := bootFail.Load()
	switch {
	case why == nil:
		return ""
	case *why == "":
		return " It starts with the computer."
	}
	return " It doesn't start with the computer: " + strings.TrimRight(*why, ".") + "."
}

// startServer starts this computer's server: as the service if there is one, else by itself. Tests
// have their own: this program is not the app there.
var startServer = func() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if canBoot() && service.On() {
		if err = service.Begin(); err == nil {
			return nil
		}
		slog.Warn("the service did not start", "error", err)
	}
	return server.Launch([]string{exe, "serve"}, filepath.Join(claude.StateHome(), "claude-terminus", "server.log"))
}
