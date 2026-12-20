package todo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMoveTo(t *testing.T) {
	in := "- Shop ^aaaa\n  - Totals ^bbbb\n    - Cents ^cccc\n  - Search ^dddd\n\n- Home ^eeee\n  - Plants ^ffff\n"
	got, ok := moveTo(in, "bbbb", "home")
	want := "- Shop ^aaaa\n  - Search ^dddd\n\n- Home ^eeee\n  - Plants ^ffff\n  - Totals ^bbbb\n    - Cents ^cccc\n"
	if !ok || got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	got, ok = moveTo(in, "dddd", "")
	want = "- Search ^dddd\n\n- Shop ^aaaa\n  - Totals ^bbbb\n    - Cents ^cccc\n\n- Home ^eeee\n  - Plants ^ffff\n"
	if !ok || got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if _, ok := moveTo(in, "bbbb", "Garden"); ok {
		t.Error("moved to a theme that isn't there")
	}
}

func TestAddUnder(t *testing.T) {
	list := "- Shop ^tth1\n  - Release ^aaa1\n    - Tag it ^sss1\n  - Other ^aaa2\n\n- Home ^tth2\n"
	got, ok := addUnder(list, "aaa1", "Write the email ^sss2")
	want := "- Shop ^tth1\n  - Release ^aaa1\n    - Tag it ^sss1\n    - Write the email ^sss2\n  - Other ^aaa2\n\n- Home ^tth2\n"
	if !ok || got != want {
		t.Fatalf("got %q", got)
	}
	got, ok = addUnder(list, "aaa2", "Last one")
	if !ok || !strings.Contains(got, "  - Other ^aaa2\n    - Last one\n\n- Home") {
		t.Fatalf("at the end of a theme: %q", got)
	}
	if _, ok := addUnder(list, "zz", "x"); ok {
		t.Fatal("no such item")
	}
	if e := (Entry{Text: "Tag it", Under: "Release"}); e.line() != `Tag it (a subtask of "Release")` {
		t.Fatal(e.line())
	}
}

func TestCrowded(t *testing.T) {
	list := "- Shop\n" + strings.Repeat("  - a task\n", 7) + "  + done one\n\n- Home\n" + strings.Repeat("  - b task\n", 6)
	got := crowded(Parse(list))
	if len(got) != 1 || got[0] != "- Shop (7 open items under it)" {
		t.Fatalf("%q", got)
	}
}

func TestAddUnderInCompiler(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	os.MkdirAll(filepath.Join(dir, "config", "claude-terminus"), 0o700)
	target := filepath.Join(dir, "notes-claude.md")
	os.WriteFile(filepath.Join(dir, "config", "claude-terminus", "todo.json"), []byte(`{"target":"`+target+`"}`), 0o600)
	os.WriteFile(target, []byte("- Shop\n  - Release | 1.2 on stage\n  - Logo\n"), 0o644)
	c := NewCompiler(LoadConfig())
	c.Changed, c.Post, c.After = func() {}, func(f func()) { f() }, func(time.Duration, func()) {}
	release := Parse(c.Text())[0].Children[0]
	id, err := c.AddUnder(release, "  Write   the email ")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(c.Text(), "  - Release | 1.2 on stage ^"+release.ID+"\n    - Write the email ^"+id+"\n  - Logo") {
		t.Errorf("%s", c.Text())
	}
	// Claude is told it is the user's, and under what.
	if n := len(c.State.Added); n != 1 || c.State.Added[0].line() != `Write the email (a subtask of "Release")` {
		t.Errorf("%+v", c.State.Added)
	}
	if msg := c.message("", c.Text()); !strings.Contains(msg, `- Write the email (a subtask of "Release")`) {
		t.Errorf("not in the message:\n%s", msg)
	}
	if _, err := c.AddUnder(release, " "); err == nil {
		t.Error("no text")
	}
	if _, err := c.AddUnder(&Item{ID: "zzzz"}, "x"); err == nil {
		t.Error("no such task")
	}
}

func TestCrowdedInMessage(t *testing.T) {
	c := &Compiler{Config: &Config{}}
	full := "- Shop\n" + strings.Repeat("  - a task\n", 8)
	if msg := c.message("", full); !strings.Contains(msg, "## Too many open items in one place (more than 6): divide them\n\n- Shop (8 open items under it)") {
		t.Errorf("%s", msg)
	}
	if msg := c.message("", "- Shop\n  - one\n"); strings.Contains(msg, "Too many") {
		t.Error("not crowded")
	}
	// Steps count too: a task with more than 6 subtasks.
	if got := crowded(Parse("- Shop\n  - Release\n" + strings.Repeat("    - step\n", 7))); len(got) != 1 || got[0] != "- Release (7 open items under it)" {
		t.Errorf("%q", got)
	}
}
