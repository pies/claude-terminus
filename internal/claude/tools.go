package claude

import (
	"context"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// Tool is a program the app runs, as the user's login shell finds it.
type Tool struct {
	Name    string
	Needed  bool   // the app does not work without it
	For     string // what the app uses it for
	Install string // how to get it
	Path    string // "": not found
	Version string
}

// Tools looks for the programs the app runs, in one run of the login shell.
func Tools() []Tool {
	tools := []Tool{
		{Name: "claude", Needed: true, For: "Claude Code runs every session.",
			Install: "curl -fsSL https://claude.ai/install.sh | bash"},
		{Name: "git", For: "/diff, and the files that @ offers in a repository.",
			Install: "the git package"},
		{Name: "xdg-terminal-exec", For: "Opens screens such as /permissions in a terminal.",
			Install: "the xdg-terminal-exec package"},
	}
	if runtime.GOOS == "darwin" { // Terminal.app opens Claude Code's view there
		tools = tools[:2]
		tools[1].Install = "xcode-select --install"
	}
	script := ""
	for _, t := range tools {
		script += "printf '%s\\t%s\\n' " + t.Name + " \"$(command -v " + t.Name + ")\"; "
	}
	script += "command -v claude >/dev/null && printf 'claude-version\\t%s\\n' \"$(claude --version 2>/dev/null | head -n1)\""
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, Shell(), "-lc", script).Output()
	found := map[string]string{}
	for line := range strings.Lines(string(out)) {
		if name, value, ok := strings.Cut(strings.TrimRight(line, "\n"), "\t"); ok {
			found[name] = strings.TrimSpace(value)
		}
	}
	for i := range tools {
		tools[i].Path = found[tools[i].Name]
	}
	tools[0].Version = found["claude-version"]
	return tools
}
