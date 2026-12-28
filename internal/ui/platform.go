package ui

import (
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"claude-terminus/internal/claude"
)

// mac is whether the app runs on macOS, where ⌘ takes the place of Ctrl in the app's shortcuts
// (the prompt's Ctrl keys stay as in a terminal) and Terminal.app opens Claude Code's own view.
const mac = runtime.GOOS == "darwin"

// macKeys are a Mac app's usual keys for these actions, before the translated ones.
var macKeys = map[string][]string{
	"win.new-here":    {"<Meta>t"},
	"win.launch":      {"<Meta>o"},
	"win.close-tab":   {"<Meta>w"},
	"app.new-window":  {"<Meta>n"},
	"win.next-tab":    {"<Meta><Shift>bracketright", "<Control>Tab"},
	"win.prev-tab":    {"<Meta><Shift>bracketleft", "<Control><Shift>Tab"},
	"win.search":      {"<Meta>f"},
	"app.quit":        {"<Meta>q"},
	"app.shortcuts":   {"<Meta>slash"},
	"app.preferences": {"<Meta>comma"},
}

// keysOf are a shortcut's keys on this system. On a Mac, an action's Ctrl is ⌘ and its Alt
// (Option, which types characters there) is ⌘⌥.
func keysOf(k shortcut) []string {
	if !mac {
		return k.accels
	}
	if isPrompt(k.action) {
		return k.accels
	}
	if n, ok := strings.CutPrefix(k.action, "win.tab-"); ok && len(n) == 1 {
		return []string{"<Meta>" + n}
	}
	out := slices.Clone(macKeys[k.action])
	for _, a := range k.accels {
		switch {
		case strings.Contains(a, "<Ctrl>"):
			a = strings.ReplaceAll(a, "<Ctrl>", "<Meta>")
		case strings.Contains(a, "<Alt>"):
			a = "<Meta>" + a
		}
		if !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	return out
}

// keyLabel is how the first key of an action reads on this system, such as Ctrl+Shift+K, or
// ⇧⌘K on a Mac; "" if it has none.
func (a *App) keyLabel(action string) string {
	keys := actionKeys(a.keys)[action]
	if len(keys) == 0 {
		return ""
	}
	return comboOf(keys[0]).label()
}

// withKey adds an action's key to a tooltip: "To Do (Ctrl+Shift+K)".
func (a *App) withKey(text, action string) string {
	if k := a.keyLabel(action); k != "" {
		return text + " (" + k + ")"
	}
	return text
}

// keyTip is a tooltip with an action's key, as it is when it shows.
func keyTip(w gtk.Widgetter, text, action string) {
	b := gtk.BaseWidget(w)
	b.SetHasTooltip(true)
	b.ConnectQueryTooltip(func(_, _ int, _ bool, tip *gtk.Tooltip) bool {
		tip.SetText(theApp.withKey(text, action))
		return true
	})
}

// terminal runs a shell command line in a new terminal window, in a folder.
func terminal(dir, line string) error {
	if mac {
		script := "cd " + claude.ShellQuote(dir) + " && " + line
		quote := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace
		cmd := exec.Command("osascript",
			"-e", `tell application "Terminal"`,
			"-e", "activate",
			"-e", `do script "`+quote(script)+`"`,
			"-e", "end tell")
		return cmd.Run()
	}
	run := exec.Command("xdg-terminal-exec", claude.Shell(), "-lc", line)
	run.Dir = dir
	if err := run.Start(); err != nil {
		return err
	}
	go run.Wait()
	return nil
}

// macMenus puts the app's commands in the Mac's menu bar.
func (a *App) macMenus() {
	bar := gio.NewMenu()
	for _, m := range []struct {
		title    string
		sections [][][2]string
	}{
		{"File", [][][2]string{
			{{"New Tab", "win.new-here"}, {"Open a Session…", "win.launch"}, {"New Window", "app.new-window"}},
			{{"Close Tab", "win.close-tab"}},
		}},
		{"View", [][][2]string{
			{{"All Sessions…", "win.all-sessions"}, {"Projects…", "win.projects"}, {"To Do", "win.todo"}},
			{{"Larger Text", "app.zoom-in"}, {"Smaller Text", "app.zoom-out"}, {"Normal Text", "app.zoom-reset"}},
		}},
		{"Help", [][][2]string{
			{{"Keyboard Shortcuts", "app.shortcuts"}, {"What's New", "app.whats-new"}, {"Check Setup…", "app.check-setup"}, {"Report a Problem…", "app.report-bug"}},
		}},
	} {
		menu := gio.NewMenu()
		for _, section := range m.sections {
			part := gio.NewMenu()
			for _, item := range section {
				part.Append(item[0], item[1])
			}
			menu.AppendSection("", part)
		}
		bar.AppendSubmenu(m.title, menu)
	}
	a.SetMenubar(bar)
}

// followMacAppearance keeps light or dark as macOS has it, which GTK does not read there.
func followMacAppearance() {
	dark := func() bool {
		out, err := exec.Command("defaults", "read", "-g", "AppleInterfaceStyle").Output()
		return err == nil && strings.TrimSpace(string(out)) == "Dark"
	}
	set := func(d bool) {
		scheme := adw.ColorSchemeForceLight
		if d {
			scheme = adw.ColorSchemeForceDark
		}
		adw.StyleManagerGetDefault().SetColorScheme(scheme)
	}
	now := dark()
	set(now)
	go func() {
		for {
			time.Sleep(3 * time.Second)
			if d := dark(); d != now {
				now = d
				idle(func() { set(d) })
			}
		}
	}()
}
