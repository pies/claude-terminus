// Package service has the server started with the computer: by systemd, or by launchd on a Mac. The
// service is the user's own, so nothing here needs root.
package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"claude-terminus/internal/claude"
)

const (
	unit  = "terminus-server.service"
	agent = "local.pies.terminus-server"
	mac   = runtime.GOOS == "darwin"
)

// File is where the service is written down.
func File() string {
	if mac {
		return filepath.Join(claude.Home, "Library", "LaunchAgents", agent+".plist")
	}
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		dir = filepath.Join(claude.Home, ".config")
	}
	return filepath.Join(dir, "systemd", "user", unit)
}

// text is that file. The server ends without an error when the desktop app on this computer
// takes over with its own: then it isn't started again.
func text(onMac bool, program, log string) string {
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
Description=Claude Terminus server
StartLimitIntervalSec=0

[Service]
ExecStart="` + quoted + `" serve
Restart=on-failure
RestartSec=30
# What Claude started in the background goes on when the server is updated, and one program that
# takes all the memory does not end every session.
KillMode=process
OOMPolicy=continue
Environment=TERMINUS_SERVICE=1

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

// Runs: the server that runs is the service's, not one that the desktop app started.
func Runs() bool {
	if mac {
		out, err := exec.Command("launchctl", "print", domain()+"/"+agent).Output()
		return err == nil && strings.Contains(string(out), "state = running")
	}
	return command("systemctl", "--user", "is-active", "--quiet", unit) == nil
}

// On is whether it starts with the computer.
func On() bool {
	if mac {
		_, err := os.Stat(File())
		return err == nil
	}
	return command("systemctl", "--user", "is-enabled", "--quiet", unit) == nil
}

// Write writes the service down, for this program. Start makes it known.
func Write(program string) error {
	data := text(mac, program, filepath.Join(claude.StateHome(), "claude-terminus", "server.log"))
	if have, err := os.ReadFile(File()); err == nil && string(have) == data {
		return nil
	}
	return claude.WriteFile(File(), []byte(data), 0o644)
}

// For says whether the service is written down for this program.
func For(program string) bool {
	have, err := os.ReadFile(File())
	return err == nil && string(have) == text(mac, program, filepath.Join(claude.StateHome(), "claude-terminus", "server.log"))
}

// Standalone is whether it is that of terminus-server, not of the desktop app.
func Standalone() bool {
	have, err := os.ReadFile(File())
	return err == nil && strings.Contains(string(have), "/terminus-server")
}

// Ready says why the system can't start services for this user; nil: it can. It makes systemctl
// --user work, also in a shell that lacks its variable (su, some SSH).
func Ready() error {
	if mac {
		return nil
	}
	if os.Getenv("XDG_RUNTIME_DIR") == "" {
		os.Setenv("XDG_RUNTIME_DIR", fmt.Sprintf("/run/user/%d", os.Getuid()))
	}
	return command("systemctl", "--user", "show-environment")
}

// Start has the service start with the computer; with now, it (re)starts it at once too.
func Start(now bool) error {
	if mac {
		if !now {
			return nil // at the next login
		}
		exec.Command("launchctl", "bootout", domain()+"/"+agent).Run() // the one before
		var err error
		for range 10 { // it takes a moment to go
			if err = command("launchctl", "bootstrap", domain(), File()); err == nil {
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

// Begin starts it, if it doesn't run.
func Begin() error {
	if mac {
		return command("launchctl", "kickstart", domain()+"/"+agent)
	}
	return command("systemctl", "--user", "start", unit)
}

// Remove stops it, if stop, and has it not start any more.
func Remove(stop bool) error {
	if _, err := os.Stat(File()); err != nil {
		return nil
	}
	if mac {
		if stop {
			exec.Command("launchctl", "bootout", domain()+"/"+agent).Run()
		}
	} else {
		words := []string{"systemctl", "--user", "disable", unit}
		if stop {
			words = append(words, "--now")
		}
		if err := command(words...); err != nil {
			return err
		}
	}
	if err := os.Remove(File()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if !mac {
		command("systemctl", "--user", "daemon-reload")
	}
	return nil
}

// Lingers is whether the user's services run while the user is not logged in; Linger changes that,
// for all of them.
func Lingers() bool {
	out, err := exec.Command("loginctl", "show-user", userName(), "--property=Linger", "--value").Output()
	if err != nil { // it says so of users who are logged in, or linger
		return false
	}
	return strings.TrimSpace(string(out)) == "yes"
}

func Linger(on bool) error {
	if on {
		return command("loginctl", "enable-linger", userName()) // by name: an app is not always in a login session
	}
	return command("loginctl", "disable-linger", userName())
}

func userName() string { return fmt.Sprint(os.Getuid()) }

// asService: this process is the service. What says so is not for the programs it starts: another
// server among them would take itself for the service.
var asService = func() bool {
	is := os.Getenv("TERMINUS_SERVICE") != ""
	os.Unsetenv("TERMINUS_SERVICE")
	if is {
		for _, name := range []string{"INVOCATION_ID", "JOURNAL_STREAM", "SYSTEMD_EXEC_PID", "MANAGERPID", "MEMORY_PRESSURE_WATCH", "MEMORY_PRESSURE_WRITE"} {
			os.Unsetenv(name)
		}
	}
	return is
}()

// Environment is what programs of the desktop get, now: a service that started before the user
// logged in has nothing of it, such as the SSH agent and the display. nil unless this is the service.
func Environment() []string {
	if !asService || mac {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, "systemctl", "--user", "show-environment").Output()
	return environment(string(out))
}

func environment(shown string) (out []string) {
	for _, line := range strings.Split(shown, "\n") {
		name, value, ok := strings.Cut(line, "=")
		if !ok || name == "CLAUDECODE" || strings.HasPrefix(name, "CLAUDE_") || strings.HasPrefix(value, "$'") { // (one with odd characters, quoted)
			continue
		}
		out = append(out, name+"="+value)
	}
	return out
}
