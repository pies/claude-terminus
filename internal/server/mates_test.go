package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"terminus/internal/claude"
	"terminus/internal/project"
)

// Sessions of one project hear of each other with a prompt, once for each news.
func TestMates(t *testing.T) {
	f, path := setUp(t)
	s := lastServer
	repo, elsewhere := t.TempDir(), t.TempDir()
	os.MkdirAll(filepath.Join(repo, ".git"), 0o755)
	os.MkdirAll(filepath.Join(repo, "sub"), 0o755)
	ids := map[string]string{}
	d := &device{}
	d.connect(t, path)
	for i, name := range []string{"main", "child", "other"} {
		ids[name] = strings.Repeat(string(rune('a'+i)), 8) + id[8:]
		cwd := map[string]string{"main": repo, "child": filepath.Join(repo, "sub"), "other": elsewhere}[name]
		if _, err := s.open(&Open{ID: ids[name], Title: "The " + name, Setup: Setup{Cwd: cwd}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.spaces.put(&project.Space{ID: strings.ReplaceAll(repo, "/", "-"), Groups: []project.Group{{ID: "g"}},
		Tabs: []project.Tab{{Key: "1", ID: ids["main"], Group: "g"}, {Key: "2", ID: ids["child"], Group: "g"}}}, false); err != nil {
		t.Fatal(err)
	}
	says := func(name, text string) {
		t.Helper()
		ask(t, d.Client, Call{Do: "prompt", Key: ids[name], Prompt: &Prompt{Text: text}})
	}
	const note = "other-sessions"

	says("other", "Water the plants")
	says("main", "Fix the <b> total")
	if n := f.got(note); n != 0 {
		t.Fatalf("%d were told of somebody", n)
	}
	h := s.find(ids["main"])
	h.mu.Lock()
	h.changedFiles([]claude.Change{{Path: filepath.Join(repo, "cart.go")}})
	h.mu.Unlock()

	says("child", "Check the tests")
	if n := f.got(note, "Check the tests", "Fix the", "The main", "this is its child", `[\"cart.go\"]`); n != 1 {
		t.Errorf("the child doesn't know: %q", f.sent)
	}
	if f.got(note, "plants") != 0 {
		t.Error("told of one that works elsewhere")
	}
	says("child", "And again") // no news
	says("child", "/compact")
	if n := f.got(note); n != 1 {
		t.Errorf("told %d times", n)
	}
	says("main", "Go on")
	if f.got(note, "Go on", "And again", "a child of this session") != 1 {
		t.Errorf("the main one doesn't know: %q", f.sent)
	}
	says("main", "/cost")
	if f.got("/cost", note) != 0 {
		t.Error("a command has a note with it")
	}
	s.closeSession(s.find(ids["child"]))
	says("main", "Alone?")
	if f.got(note, "Alone?") != 0 {
		t.Error("told of a closed one")
	}
}

func TestProjectRoot(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	sub := filepath.Join(home, "app", "src")
	os.MkdirAll(sub, 0o755)
	for _, c := range [][2]string{{home, ""}, {sub, sub}} {
		if got := projectRoot(c[0]); got != c[1] {
			t.Errorf("%s: %s", c[0], got)
		}
	}
	os.WriteFile(filepath.Join(home, "app", ".git"), nil, 0o600) // a worktree's is a file
	os.Mkdir(filepath.Join(home, ".git"), 0o755)
	if got := projectRoot(sub); got != filepath.Join(home, "app") {
		t.Error(got)
	}
}

// Two that work at the same time and change one file hear of it at their next step, once in a turn.
func TestSameFile(t *testing.T) {
	_, _ = setUp(t)
	s := lastServer
	repo := t.TempDir()
	os.MkdirAll(filepath.Join(repo, ".git"), 0o755)
	type one struct {
		h *Session
		f *fake
	}
	all := map[string]one{}
	for i, name := range []string{"A", "B", "away", "idle"} {
		f := &fake{}
		s.start = func(claude.Options, func(*claude.Message), func(int, string)) (Runner, error) { return f, nil }
		cwd := repo
		if name == "away" {
			cwd = t.TempDir()
		}
		key, err := s.open(&Open{ID: strings.Repeat(string(rune('a'+i)), 8) + id[8:], Title: "The " + name, Setup: Setup{Cwd: cwd}})
		if err != nil {
			t.Fatal(err)
		}
		h := s.find(key)
		h.mu.Lock()
		h.prompt(&Call{Prompt: &Prompt{Text: "Work " + name}})
		h.mu.Unlock()
		all[name] = one{h, f}
	}
	change := func(name string) {
		h := all[name].h
		h.mu.Lock()
		defer h.mu.Unlock()
		h.changedFiles([]claude.Change{{Path: filepath.Join(repo, "cart.go")}})
	}
	step := func(name string) {
		h := all[name].h
		h.mu.Lock()
		defer h.mu.Unlock()
		view{h}.ToolCall(&claude.Activity{ID: "t"})
	}
	told := func(name string) int { return all[name].f.got("both changed the same file") }
	change("idle")
	end := all["idle"].h
	end.mu.Lock()
	end.s.Busy = false
	end.Changed()
	end.mu.Unlock()
	change("away")
	change("A")
	step("A")
	if told("A") != 0 {
		t.Error("warned of one that doesn't work, or works elsewhere")
	}
	change("B")
	if told("A")+told("B") != 0 {
		t.Error("warned between two steps, which would start a turn")
	}
	step("A")
	step("B")
	if all["A"].f.got("both changed the same file", "cart.go", "The B", "Work B") != 1 || all["B"].f.got("both changed", "The A") != 1 {
		t.Errorf("%q %q", all["A"].f.sent, all["B"].f.sent)
	}
	change("A")
	change("B")
	step("A")
	step("B")
	if told("A") != 1 || told("B") != 1 || told("away")+told("idle") != 0 {
		t.Error("told again in the same turn, or one too many", told("A"), told("B"), told("away"), told("idle"))
	}
}
