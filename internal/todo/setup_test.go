package todo

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// testList is a list in a test's own folder, with text in its file, that runs what it would
// post or do later at once. It gives the list, the folder and the file.
func testList(t *testing.T, text string) (*Compiler, string, string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	target := filepath.Join(dir, "notes-claude.md")
	os.WriteFile(target, []byte(text), 0o644)
	return quiet(NewCompiler(&Config{Target: target})), dir, target
}

// appList is testList with the app's config file, as the MCP and the command line read it;
// withSource gives it notes.md as the user's own list.
func appList(t *testing.T, text string, withSource bool) (*Compiler, string, string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	os.MkdirAll(filepath.Join(dir, "config", "claude-terminus"), 0o700)
	target := filepath.Join(dir, "notes-claude.md")
	cfg := `{"target":"` + target + `"}`
	if withSource {
		cfg = `{"target":"` + target + `","source":"` + filepath.Join(dir, "notes.md") + `"}`
	}
	os.WriteFile(filepath.Join(dir, "config", "claude-terminus", "todo.json"), []byte(cfg), 0o600)
	os.WriteFile(target, []byte(text), 0o644)
	return quiet(NewCompiler(LoadConfig())), dir, target
}

func quiet(c *Compiler) *Compiler {
	c.Changed, c.Post, c.After = func() {}, func(f func()) { f() }, func(time.Duration, func()) {}
	return c
}
