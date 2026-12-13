package todo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"claude-terminus/internal/claude"
)

func TestTaskSessionIdle(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	old := claude.ProjectsDir
	claude.ProjectsDir = filepath.Join(dir, "projects")
	defer func() { claude.ProjectsDir = old }()
	os.MkdirAll(filepath.Join(dir, "config", "claude-terminus"), 0o700)
	target := filepath.Join(dir, "notes-claude.md")
	os.WriteFile(filepath.Join(dir, "config", "claude-terminus", "todo.json"), []byte(`{"target":"`+target+`","source":"`+filepath.Join(dir, "notes.md")+`"}`), 0o600)
	os.WriteFile(target, []byte("- Shop\n  - Call the bakery | not called yet - ABC-7\n"), 0o644)
	c := NewCompiler(LoadConfig())
	posted := make(chan bool, 1)
	c.Changed, c.After = func() {}, func(time.Duration, func()) {}
	c.Post = func(f func()) { f(); posted <- true }
	var asked []string
	answer := "Called; they have rye flour"
	c.quick = func(_, message string) (string, error) { asked = append(asked, message); return answer, nil }
	task := Parse(c.Text())[0].Children[0].ID
	c.LinkSession(task, "s-1")

	path := filepath.Join(dir, "projects", "-shop", "s-1.jsonl")
	os.MkdirAll(filepath.Dir(path), 0o700)
	say := func(user bool, text string) {
		f, _ := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		defer f.Close()
		if user {
			f.WriteString(`{"type":"user","message":{"role":"user","content":"` + text + `"}}` + "\n")
		} else {
			f.WriteString(`{"type":"assistant","message":{"role":"assistant","id":"m` + text + `","content":[{"type":"text","text":"` + text + `"}]}}` + "\n")
		}
	}
	idle := func() {
		c.TaskSessionIdle("s-1")
		select {
		case <-posted:
		case <-time.After(200 * time.Millisecond):
		}
	}
	say(true, "call them")
	say(false, "I called, they have rye flour.")
	idle()
	if len(asked) != 1 || !strings.Contains(asked[0], "Call the bakery | not called yet") || !strings.Contains(asked[0], "rye flour") {
		t.Fatalf("%q", asked)
	}
	if got := c.Text(); !strings.Contains(got, "  - Call the bakery | Called; they have rye flour - ABC-7 ^"+task) {
		t.Fatalf("%s", got)
	}
	// Nothing new said: no call.
	idle()
	// The session changed the task itself: no call either.
	changed, _ := changeItem(c.Text(), task, func(mark, _ string) (string, string) { return mark, "Call the bakery | ordered 5 kg - ABC-7" })
	c.keep(changed)
	say(true, "order 5 kg")
	say(false, "Ordered.")
	idle()
	if len(asked) != 1 {
		t.Errorf("asked again: %q", asked)
	}
	// After that, new talk is asked about; SAME changes nothing.
	say(true, "anything else?")
	say(false, "No.")
	answer = "SAME"
	idle()
	if len(asked) != 2 || !strings.Contains(c.Text(), "ordered 5 kg") {
		t.Errorf("%q\n%s", asked, c.Text())
	}
	// Finished: ticked, with its last details.
	say(true, "they delivered it")
	say(false, "Great, all done.")
	answer = "DONE: Delivered on Monday"
	idle()
	if got := c.Text(); !strings.Contains(got, "  + Call the bakery | Delivered on Monday - ABC-7 ^"+task) {
		t.Errorf("%s", got)
	}
}
