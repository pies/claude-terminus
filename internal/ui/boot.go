package ui

import (
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/server"
	"claude-terminus/internal/service"
)

// While sessions are kept running, or other devices can connect, this computer's server starts with the computer, before the app
// and before anyone logs in: as a service of systemd (internal/service), the one that
// terminus-server install makes too. The app then has the service started when it needs the server.

var (
	bootMu   sync.Mutex
	keepBoot atomic.Bool            // keepSetting, for any goroutine
	bootFail atomic.Pointer[string] // why it can't be; nil: not known yet; "": it does
)

// canBoot: not on a Mac, where the app's server is still untried as a service, and not for tests
// (another state folder, or a program of another name): there is one service per user.
func canBoot() bool {
	exe, err := os.Executable()
	return err == nil && filepath.Base(exe) == "claude-terminus" && runtime.GOOS == "linux" && claude.StateHome() == filepath.Join(claude.Home, ".local", "state")
}

func wantBoot() bool { return keepBoot.Load() || server.SavedNetwork().On }

// matchBoot has the server start with the computer, or not, as the settings say. Whether the
// network can reach it is another matter: without that, only this user's programs can, by its socket. A server
// that runs goes on: the service takes over the next time one starts.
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
	if !wantBoot() {
		bootFail.Store(nil)
		if service.For(exe) {
			if err := service.Remove(false); err != nil {
				slog.Warn("the server still starts with the computer", "error", err)
			}
		}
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
		return ". The server starts with the computer"
	}
	return ". The server doesn't start with the computer: " + *why
}

// startServer starts this computer's server: as the service if there is one, else by itself.
func startServer() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if canBoot() && wantBoot() && service.On() {
		if err = service.Begin(); err == nil {
			return nil
		}
		slog.Warn("the service did not start", "error", err)
	}
	return server.Launch([]string{exe, "serve"}, filepath.Join(claude.StateHome(), "claude-terminus", "server.log"))
}
