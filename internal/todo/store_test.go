package todo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStore(t *testing.T) {
	s, err := openStore(filepath.Join(t.TempDir(), "todo.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	text := "- Shop ^aaaa\n  - fix totals | merged - ABC-1 ^bbbb\n    + the tests ^cccc\n  - logo ^dddd\n\n- loose one ^eeee\n\n- Garden ^ffff\n  - seeds ^gggg\n"
	if err := s.save(text); err != nil {
		t.Fatal(err)
	}
	if got, err := s.load(); err != nil || got != text {
		t.Errorf("%v\n%s", err, got)
	}
	if err := s.save("- a ^aaaa\n- b\n"); err == nil {
		t.Error("an item without an ID was kept")
	}
}

func TestCopiedIDs(t *testing.T) {
	n := 0
	got, changed := withIDs("- a ^aaaa\n  - b ^aaaa\n  - c\n", func() string { n++; return []string{"", "xxxx", "yyyy"}[n] })
	if !changed || got != "- a ^aaaa\n  - b ^xxxx\n  - c ^yyyy\n" {
		t.Errorf("%q", got)
	}
}

func TestMoveToStore(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	target := filepath.Join(dir, "claude.md")
	os.WriteFile(target, []byte("- Shop\n  - fix totals\n"), 0o644)
	c := NewCompiler(&Config{Target: target})
	c.Changed, c.Post, c.After = func() {}, func(f func()) { f() }, func(time.Duration, func()) {}
	if c.Error != "" || !strings.HasPrefix(c.Text(), "- Shop ^") || len(Parse(c.Text())[0].Children) != 1 {
		t.Fatalf("%q %q", c.Error, c.Text())
	}
	if _, err := os.Stat(target); err == nil {
		t.Error("the old file is still there")
	}
	if _, err := os.Stat(target + ".imported"); err != nil {
		t.Error("no copy of the old file")
	}
	c.write(c.Text() + "\n- Garden\n")
	again := NewCompiler(&Config{Target: target}) // read from the database
	if again.Text() != c.Text() || !strings.Contains(again.Text(), "- Garden ^") {
		t.Errorf("%q\n%q", again.Text(), c.Text())
	}
}

func TestCLI(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	os.MkdirAll(filepath.Join(dir, "config", "claude-terminus"), 0o700)
	target := filepath.Join(dir, "notes-claude.md")
	os.WriteFile(filepath.Join(dir, "config", "claude-terminus", "todo.json"), []byte(`{"target":"`+target+`","source":"`+filepath.Join(dir, "notes.md")+`"}`), 0o600)
	os.WriteFile(target, []byte("- Shop\n  - fix totals\n"), 0o644)
	c := NewCompiler(LoadConfig()) // takes the file in
	c.Changed, c.Post, c.After = func() {}, func(f func()) { f() }, func(time.Duration, func()) {}
	run := func(args ...string) (string, int) {
		var out, errs strings.Builder
		code := CLI(args, dir, &out, &errs)
		return out.String() + errs.String(), code
	}
	if _, code := run("add", "--under", "shop", "fix the logo | it is blurry"); code != 0 {
		t.Fatal(code)
	}
	if _, code := run("add", "call the bakery"); code != 0 {
		t.Fatal(code)
	}
	list, _ := run("list")
	items := Parse(list)
	if len(items) != 2 || items[0].Text != "call the bakery" || len(items[1].Children) != 2 || items[1].Children[1].Text != "fix the logo | it is blurry" {
		t.Fatalf("%s", list)
	}
	id := items[1].Children[0].ID
	if _, code := run("done", id); code != 0 {
		t.Fatal(code)
	}
	if _, code := run("edit", "^"+items[0].ID, "call the bakery | about flour"); code != 0 {
		t.Fatal(code)
	}
	if out, code := run("--dir", dir, "list"); code != 0 || !strings.Contains(out, "call the bakery") {
		t.Errorf("%d %s", code, out)
	}
	if out, code := run("done", "zzzz"); code != 1 || !strings.Contains(out, "no item") {
		t.Errorf("%d %s", code, out)
	}
	// A subtask, under a task by its ID (with or without its "^").
	logo := items[1].Children[1].ID
	if _, code := run("add", "--parent", "^"+logo, "find the svg"); code != 0 {
		t.Fatal(code)
	}
	if out, code := run("add", "--parent", "zzzz", "x"); code != 1 || !strings.Contains(out, "no item has the ID zzzz") {
		t.Errorf("%d %s", code, out)
	}
	// The app sees it all.
	text := c.Text()
	if !strings.Contains(text, "  + fix totals ^"+id) || !strings.HasPrefix(text, "- call the bakery | about flour ^") ||
		!strings.Contains(text, "^"+logo+"\n    - find the svg ^") {
		t.Errorf("%s", text)
	}
}
