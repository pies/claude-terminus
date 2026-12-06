package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// setUpPlatform prepares a Mac: GTK's files in the app bundle, the PATH of the user's shell (an
// app started from the Finder gets a bare one), and no App Nap, which would slow the app down
// while it waits for Claude in the background.
func setUpPlatform() {
	if exe, err := os.Executable(); err == nil {
		exe, _ = filepath.EvalSymlinks(exe)
		if i := strings.Index(exe, ".app/Contents/MacOS/"); i >= 0 {
			res := exe[:i] + ".app/Contents/Resources"
			os.Setenv("XDG_DATA_DIRS", filepath.Join(res, "share"))
			os.Setenv("GSETTINGS_SCHEMA_DIR", filepath.Join(res, "share", "glib-2.0", "schemas"))
			os.Setenv("GTK_DATA_PREFIX", res)
		}
	}
	if os.Getenv("SHELL") == "" {
		os.Setenv("SHELL", "/bin/zsh")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	const mark = "__claude_terminus_path__"
	out, _ := exec.CommandContext(ctx, os.Getenv("SHELL"), "-lic", "printf '\\n"+mark+"%s\\n' \"$PATH\"").Output()
	for line := range strings.Lines(string(out)) {
		if path, ok := strings.CutPrefix(strings.TrimSpace(line), mark); ok && path != "" {
			os.Setenv("PATH", path)
		}
	}
	exec.Command("defaults", "write", appID, "NSAppSleepDisabled", "-bool", "YES").Run()
}

// platformArgs drops what the Finder may add to the arguments.
func platformArgs(args []string) []string {
	out := args[:0:0]
	for _, a := range args {
		if !strings.HasPrefix(a, "-psn_") {
			out = append(out, a)
		}
	}
	return out
}
