package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/server"
	"claude-terminus/internal/service"
)

const mac = runtime.GOOS == "darwin"

func program() string { return filepath.Join(claude.Home, ".local", "bin", "terminus-server") }

func install(out io.Writer, now bool) error {
	if os.Getuid() == 0 && os.Getenv("SUDO_USER") != "" {
		return errors.New("run this without sudo: the server is yours, and runs as you")
	}
	if err := service.Ready(); err != nil {
		return fmt.Errorf("systemd doesn't run for this user, so the server can't be started with the computer: %w.\nYou can start it by yourself with: terminus-server serve", err)
	}
	// An update must not cut sessions short. The server that runs may also be the desktop app's.
	other := false
	if k, err := connect(); err == nil {
		k.Close()
		if other = !service.Runs(); !other && !now {
			if _, err := ask(server.Call{Do: "retire", Now: true}); err != nil {
				return fmt.Errorf("it runs already, and was not updated: %w. Try again later, or stop them with: terminus-server install --now", err)
			}
		}
	}
	to := program()
	if err := copyProgram(to); err != nil {
		return err
	}
	if err := service.Write(to); err != nil {
		return err
	}
	if !other { // else the running server is told
		if err := server.TurnLater(true); err != nil {
			return err
		}
	}
	if err := service.Start(!other); err != nil {
		return err
	}
	if !mac { // else it ends when the user logs out, and starts only when they log in
		if err := service.Linger(true); err != nil {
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
		fmt.Fprintln(out, "\nClaude Code has no login here yet: run claude once to log in, or have the main server lend a login: terminus-server login NAME mine, there.")
	}
	if len(n.Devices) > 0 {
		fmt.Fprintln(out)
		return devices(out)
	}
	fmt.Fprintln(out)
	if atTerminal() {
		if r, err := ask(server.Call{Do: "find-main"}); err == nil && len(r.Found) > 0 {
			if joined, err := chooseMain(out, r.Found); joined || err != nil {
				return err
			}
			fmt.Fprintln(out)
		}
	}
	return pair(out)
}

func uninstall(out io.Writer) error {
	if err := service.Ready(); err != nil {
		return err
	}
	if err := service.Remove(true); err != nil {
		return err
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
