package todo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTasksMoveToTheDatabase(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	target := filepath.Join(dir, "notes-claude.md")
	os.WriteFile(target, []byte("- Shop\n  - Fix totals ^ab12\n"), 0o644)
	cfg := &Config{Target: target}
	first := NewCompiler(cfg)
	state := first.stateFile()
	first.store.close()
	// state.json as it was: the tasks' data in it
	os.WriteFile(state, []byte(`{"seen":{"^ab12":100},"resolving":{"^ab12":200},"not_done":{"^ab12":{"text":"on stage only","at":300}},"sort":"oldest"}`), 0o600)

	c := NewCompiler(cfg)
	c.Changed, c.Post, c.After = func() {}, func(f func()) { f() }, func(time.Duration, func()) {}
	if c.State.Seen["^ab12"] != 100 || c.State.NotDone["^ab12"].Text != "on stage only" {
		t.Fatalf("not read from state.json: %+v", c.State)
	}
	c.save()
	data, _ := os.ReadFile(state)
	if strings.Contains(string(data), "ab12") || !strings.Contains(string(data), "oldest") {
		t.Errorf("state.json: %s", data)
	}
	c.store.close()

	again := NewCompiler(cfg)
	if again.State.Seen["^ab12"] != 100 || again.State.Resolving["^ab12"] != 200 || again.State.NotDone["^ab12"] != (Entry{Text: "on stage only", At: 300}) {
		t.Errorf("not read from the database: %+v", again.State)
	}
}
