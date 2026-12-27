package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/server"
)

// The service that starts the server with the computer: of systemd, or of launchd on a Mac. It is
// the user's own, so nothing here needs root.

const (
	unit  = "terminus-server.service"
	agent = "local.pies.terminus-server"
	mac   = runtime.GOOS == "darwin"
)

func program() string { return filepath.Join(claude.Home, ".local", "bin", "terminus-server") }

func serviceFile() string {
	if mac {
		return filepath.Join(claude.Home, "Library", "LaunchAgents", agent+".plist")
	}
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		dir = filepath.Join(claude.Home, ".config")
	}
	return filepath.Join(dir, "systemd", "user", unit)
}

// serviceText is that file. The server ends without an error when the desktop app on this computer
// takes over with its own: then it isn't started again.
func serviceText(onMac bool, program, log string) string {
	if onMac {
		esc := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace
		return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
	<key>Label</key><string>` + agent + `</string>
	<key>ProgramArguments</key><array><string>` + esc(program) + `</string><string>serve</string></array>
	<key>RunAtLoad</key><true/>
	<key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>
	<key>ThrottleInterval</key><integer>30</integer>
	<key>StandardErrorPath</key><string>` + esc(log) + `</string>
</dict></plist>
`
	}
	quoted := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "%", "%%", "$", "$$").Replace(program)
	return `[Unit]
Description=Claude sessions for Claude Terminus on other devices
StartLimitIntervalSec=0

[Service]
ExecStart="` + quoted + `" serve
Restart=on-failure
RestartSec=30

[Install]
WantedBy=default.target
`
}

func command(words ...string) error {
	text, err := exec.Command(words[0], words[1:]...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %s", strings.Join(words, " "), strings.TrimSpace(string(text)+" ("+err.Error()+")"))
	}
	return nil
}

func domain() string { return fmt.Sprintf("gui/%d", os.Getuid()) }

// serviceRuns: the server that runs is the service's, not one that the desktop app started.
func serviceRuns() bool {
	if mac {
		out, err := exec.Command("launchctl", "print", domain()+"/"+agent).Output()
		return err == nil && strings.Contains(string(out), "state = running")
	}
	return command("systemctl", "--user", "is-active", "--quiet", unit) == nil
}

func serviceOn() bool {
	if mac {
		_, err := os.Stat(serviceFile())
		return err == nil
	}
	return command("systemctl", "--user", "is-enabled", "--quiet", unit) == nil
}

func install(out io.Writer, now bool) error {
	if os.Getuid() == 0 && os.Getenv("SUDO_USER") != "" {
		return errors.New("run this without sudo: the server is yours, and runs as you")
	}
	if !mac {
		if err := userSystemd(); err != nil {
			return fmt.Errorf("systemd doesn't run for this user, so the server can't be started with the computer: %w.\nYou can start it by yourself with: terminus-server serve", err)
		}
	}
	// An update must not cut sessions short. The server that runs may also be the desktop app's.
	other := false
	if k, err := connect(); err == nil {
		k.Close()
		if other = !serviceRuns(); !other && !now {
			if _, err := ask(server.Call{Do: "retire", Now: true}); err != nil {
				return fmt.Errorf("it runs already, and was not updated: %w. Try again later, or stop them with: terminus-server install --now", err)
			}
		}
	}
	to := program()
	if err := copyProgram(to); err != nil {
		return err
	}
	if err := claude.WriteFile(serviceFile(), []byte(serviceText(mac, to, filepath.Join(claude.StateHome(), "claude-terminus", "server.log"))), 0o644); err != nil {
		return err
	}
	if !other { // else the running server is told
		if err := server.TurnLater(true); err != nil {
			return err
		}
	}
	if err := startService(!other); err != nil {
		return err
	}
	if !mac { // else it ends when the user logs out, and starts only when they log in
		if err := command("loginctl", "enable-linger"); err != nil {
			fmt.Fprintf(out, "It will run only while you are logged in here, as this failed: %v\nTo change that: sudo loginctl enable-linger %s\n\n", err, os.Getenv("USER"))
		}
	}
	n, err := reachable()
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "The server runs, and starts with the computer. Other devices can connect on port %d.\n", n.Port)
	if other {
		fmt.Fprintln(out, "(For now it is the desktop app's.)")
	}
	switch {
	case claude.Program() == "":
		fmt.Fprintln(out, "\nClaude Code is missing here: install it from https://claude.com/claude-code, then run claude once to log in.")
	case !mac && !claude.LoggedIn(""):
		fmt.Fprintln(out, "\nClaude Code has no login here yet: run claude once to log in.")
	}
	if len(n.Devices) > 0 {
		fmt.Fprintln(out)
		return devices(out)
	}
	fmt.Fprintln(out)
	return pair(out)
}

// userSystemd makes systemctl --user work, also in a shell that lacks its variable (su, some SSH).
func userSystemd() error {
	if os.Getenv("XDG_RUNTIME_DIR") == "" {
		os.Setenv("XDG_RUNTIME_DIR", fmt.Sprintf("/run/user/%d", os.Getuid()))
	}
	return command("systemctl", "--user", "show-environment")
}

func startService(now bool) error {
	if mac {
		if !now {
			return nil // at the next login
		}
		exec.Command("launchctl", "bootout", domain()+"/"+agent).Run() // the one before
		var err error
		for range 10 { // it takes a moment to go
			if err = command("launchctl", "bootstrap", domain(), serviceFile()); err == nil {
				return nil
			}
			time.Sleep(500 * time.Millisecond)
		}
		return fmt.Errorf("%w\nLog in at the Mac's own screen first: a service of yours runs only then", err)
	}
	if err := command("systemctl", "--user", "daemon-reload"); err != nil {
		return err
	}
	if err := command("systemctl", "--user", "enable", unit); err != nil {
		return err
	}
	if !now {
		return nil
	}
	return command("systemctl", "--user", "restart", unit)
}

func uninstall(out io.Writer) error {
	if mac {
		exec.Command("launchctl", "bootout", domain()+"/"+agent).Run()
	} else {
		if err := userSystemd(); err != nil {
			return err
		}
		if _, err := os.Stat(serviceFile()); err == nil {
			if err := command("systemctl", "--user", "disable", "--now", unit); err != nil {
				return err
			}
		}
	}
	if err := os.Remove(serviceFile()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if !mac {
		command("systemctl", "--user", "daemon-reload")
	}
	if err := os.Remove(program()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	fmt.Fprintln(out, "Removed. Your conversations and the paired devices are kept.")
	return nil
}

// copyProgram puts this program where it stays. The old one can be running.
func copyProgram(to string) error {
	from, err := os.Executable()
	if err != nil {
		return err
	}
	if a, err := os.Stat(from); err == nil {
		if b, err := os.Stat(to); err == nil && os.SameFile(a, b) {
			return nil
		}
	}
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	return claude.WriteFile(to, data, 0o755)
}
