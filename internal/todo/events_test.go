package todo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseWhen(t *testing.T) {
	now := time.Date(2026, 12, 13, 18, 0, 0, 0, time.Local)
	for in, want := range map[string]time.Time{
		"2026-12-16 09:00": time.Date(2026, 12, 16, 9, 0, 0, 0, time.Local),
		"2026-12-16":       time.Date(2026, 12, 16, 0, 0, 0, 0, time.Local),
		"16.12 9:00":       time.Date(2026, 12, 16, 9, 0, 0, 0, time.Local),
		"2.1":              time.Date(2027, 1, 2, 0, 0, 0, 0, time.Local),
		"09:00":            time.Date(2026, 12, 14, 9, 0, 0, 0, time.Local),
		"19:30":            time.Date(2026, 12, 13, 19, 30, 0, 0, time.Local),
	} {
		if got, err := ParseWhen(in, now); err != nil || !got.Equal(want) {
			t.Errorf("%q: %v %v", in, got, err)
		}
	}
	if _, err := ParseWhen("next week", now); err == nil {
		t.Error("no error")
	}
}

func TestEvents(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	os.MkdirAll(filepath.Join(dir, "config", "claude-terminus"), 0o700)
	target := filepath.Join(dir, "notes-claude.md")
	os.WriteFile(filepath.Join(dir, "config", "claude-terminus", "todo.json"), []byte(`{"target":"`+target+`","source":"`+filepath.Join(dir, "notes.md")+`"}`), 0o600)
	os.WriteFile(target, []byte("- Shop\n  - Release 1.2 | on stage\n  - Call the bakery\n"), 0o644)
	c := NewCompiler(LoadConfig())
	c.Changed, c.Post, c.After = func() {}, func(f func()) { f() }, func(time.Duration, func()) {}
	var happened []Event
	c.OnEvent = func(e Event) { happened = append(happened, e) }
	tasks := Parse(c.Text())[0].Children
	release, bakery := tasks[0].ID, tasks[1].ID
	now := time.Now()
	c.SetEvent(bakery, now.Add(time.Hour), "", "", "")
	c.SetEvent(release, time.Time{}, "shop 1.2 on production", "", "")

	if due := c.DueEvents(now); len(due) != 0 {
		t.Errorf("due early: %v", due)
	}
	if due := c.DueEvents(now.Add(2 * time.Hour)); len(due) != 1 || due[0].Item != bakery {
		t.Errorf("due: %v", due)
	}
	if e := c.Events()[bakery]; e.Waiting() {
		t.Error("still waiting")
	}

	q, ok := c.NextEventCheck(now)
	if !ok || q.ID != eventID+release {
		t.Fatalf("%v %v", q, ok)
	}
	c.StartCheck(q, "s-1")
	if _, ok := c.NextEventCheck(now); ok {
		t.Error("two checks at once")
	}
	c.SetCheck("s-1", "done", "Not yet. Prod runs 1.1.")
	if e := c.Events()[release]; !e.Waiting() || e.Note != "Prod runs 1.1." || len(happened) != 0 {
		t.Errorf("%+v %v", e, happened)
	}
	if _, ok := c.NextEventCheck(now.Add(10 * time.Minute)); ok {
		t.Error("checked again within half an hour")
	}
	q, ok = c.NextEventCheck(now.Add(31 * time.Minute))
	if !ok {
		t.Fatal("not checked again")
	}
	c.StartCheck(q, "s-2")
	c.SetCheck("s-2", "done", "**Happened.** Deployed at 17:40.")
	if e := c.Events()[release]; e.Waiting() || len(happened) != 1 || happened[0].Note != "Deployed at 17:40." {
		t.Errorf("%+v %v", e, happened)
	}
	c.ClearEvent(release)
	if len(c.Events()) != 1 {
		t.Errorf("%v", c.Events())
	}
}

func TestEventAfter(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	target := filepath.Join(dir, "notes-claude.md")
	os.WriteFile(target, []byte("- Shop\n  - Release the shop | 1.2 on stage - ABC-1\n  - Tell the shop people\n"), 0o644)
	c := NewCompiler(&Config{Target: target})
	c.Changed, c.Post, c.After = func() {}, func(f func()) { f() }, func(time.Duration, func()) {}
	tasks := Parse(c.Text())[0].Children
	release, tell := tasks[0], tasks[1]
	c.SetEvent(tell.ID, time.Time{}, "", release.ID, "")
	e := c.Events()[tell.ID]
	if e.Label() != "after “Release the shop”" || e.AfterDone {
		t.Fatalf("%q %+v", e.Label(), e)
	}
	if due := c.DueEvents(time.Now()); len(due) != 0 {
		t.Fatal(due)
	}
	c.Toggle(release, "Shop")
	if due := c.DueEvents(time.Now()); len(due) != 1 || due[0].Item != tell.ID {
		t.Fatalf("%+v", due)
	}
	if e := c.Events()[tell.ID]; e.Waiting() {
		t.Error("still waiting")
	}
}

func TestEventEmail(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	target := filepath.Join(dir, "notes-claude.md")
	os.WriteFile(target, []byte("- Shop\n  - Agree the fares file | asked Marek\n"), 0o644)
	c := NewCompiler(&Config{Target: target})
	c.Changed, c.Post, c.After = func() {}, func(f func()) { f() }, func(time.Duration, func()) {}
	task := Parse(c.Text())[0].Children[0]
	c.SetEvent(task.ID, time.Time{}, "", "", "Fares file for January, to Marek, 15 Dec")
	e := c.Events()[task.ID]
	if !e.ToCheck() || e.Label() != "a reply to “Fares file for January, to Marek, 15 Dec”" {
		t.Fatalf("%q", e.Label())
	}
	if due := c.DueEvents(time.Now().Add(time.Hour)); len(due) != 0 {
		t.Fatal("a reply came by itself")
	}
	q, ok := c.NextEventCheck(time.Now().Add(time.Hour))
	if !ok || !strings.Contains(q.Prompt, "reply to an email: \"Fares file for January, to Marek, 15 Dec\"") || !strings.Contains(q.Prompt, "no email access") {
		t.Fatalf("%v %s", ok, q.Prompt)
	}
}
