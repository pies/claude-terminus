package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"terminus/internal/claude"
)

// gitRepo is a repository with one commit: app/a.txt.
func gitRepo(t *testing.T) (dir string, run func(dir string, args ...string) string) {
	t.Helper()
	for _, v := range []string{"AUTHOR", "COMMITTER"} { // (git here drops GIT_…: the config has them too)
		t.Setenv("GIT_"+v+"_NAME", "T")
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	run = func(dir string, args ...string) string {
		t.Helper()
		out, err := git(dir, args...)
		if err != nil {
			t.Fatal(args, err)
		}
		return out
	}
	run(dir, "init", "-q", "-b", "main")
	run(dir, "config", "user.name", "T")
	run(dir, "config", "user.email", "t@example.com")
	write(t, filepath.Join(dir, "app", "a.txt"), "one\n")
	run(dir, "add", "-A")
	run(dir, "commit", "-qm", "First")
	return dir, run
}

func write(t *testing.T, file, text string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(file), 0o755)
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A child works on its own branch; the main session gets its request once it is free, and the worktree
// goes only when all of it is merged.
func TestChildWorktree(t *testing.T) {
	f, path := setUp(t)
	repo, run := gitRepo(t)
	d := &device{}
	d.connect(t, path)
	mainID, childID := "aaaaaaaa"+id[8:], "bbbbbbbb"+id[8:]
	open := func(id, title, cwd string) func(string) {
		t.Helper()
		ask(t, d.Client, Call{Do: "open", Open: &Open{ID: id, Title: title, Setup: Setup{Cwd: cwd}}})
		ask(t, d.Client, Call{Do: "prompt", Key: id, Prompt: &Prompt{Text: "Work, " + title}})
		f.mu.Lock()
		say := f.say
		f.mu.Unlock()
		return func(line string) {
			t.Helper()
			f.mu.Lock()
			f.say = say
			f.mu.Unlock()
			f.says(t, line)
		}
	}
	const done = `{"type":"result","subtype":"success"}`
	mainSays := open(mainID, "Main", filepath.Join(repo, "app"))
	write(t, filepath.Join(repo, "app", "a.txt"), "one, changed\n")

	r := ask(t, d.Client, Call{Do: "tree-new", Text: filepath.Join(repo, "app"), Key: mainID})
	tree := r.Tree
	if tree == nil || filepath.Dir(tree.Root) != filepath.Join(repo, ".claude/worktrees") || tree.Cwd != filepath.Join(tree.Root, "app") ||
		!tree.MainDirty || tree.Dirty || tree.Ahead != 0 || tree.MainBranch != "main" || tree.Branch != filepath.Base(tree.Root) {
		t.Fatalf("%+v", tree)
	}
	if got := run(repo, "status", "--porcelain"); got != " M app/a.txt" {
		t.Errorf("the worktree shows in the main one: %q", got)
	}
	childSays := open(childID, "Child", tree.Cwd)
	if f.got("child-session", "Work, Child", tree.Branch, askTool) != 1 || f.got("child-session") != 1 {
		t.Errorf("the child doesn't know where it is: %q", f.sent)
	}
	childSays(done)

	merge := func() (string, error) {
		r, err := d.Call(Call{Do: "mcp", MCP: &MCPCall{Session: childID, Tool: askTool, Args: map[string]string{"summary": "Adds b."}}})
		if err != nil {
			return "", err
		}
		return r.Text, nil
	}
	if _, err := d.Call(Call{Do: "mcp", MCP: &MCPCall{Session: childID, Tool: askTool}}); err == nil || !strings.Contains(err.Error(), "summary") {
		t.Error("no summary", err)
	}
	if _, err := merge(); err == nil {
		t.Error("asked with nothing to merge")
	}
	write(t, filepath.Join(tree.Root, "b.txt"), "b\n")
	if _, err := merge(); err == nil || !strings.Contains(err.Error(), "uncommitted") {
		t.Error("asked with uncommitted changes", err)
	}
	run(tree.Root, "add", "-A")
	run(tree.Root, "commit", "-qm", "Add b")
	run(tree.Root, "branch", "-m", "add-b")
	if text, err := merge(); err != nil || !strings.Contains(text, "as soon as it is free") {
		t.Error(text, err)
	}
	if f.got("asks you to merge") != 0 {
		t.Error("the main session was disturbed")
	}
	if r := ask(t, d.Client, Call{Do: "tree", Text: tree.Cwd}); !r.Tree.Asked || r.Tree.Branch != "add-b" || r.Tree.Ahead != 1 {
		t.Errorf("%+v", r.Tree)
	}

	// The user stops the main one: nothing comes until they said something.
	ask(t, d.Client, Call{Do: "interrupt", Key: mainID})
	mainSays(`{"type":"result","subtype":"error_during_execution"}`)
	time.Sleep(300 * time.Millisecond)
	if f.got("asks you to merge") != 0 {
		t.Error("it came right after the user stopped the session")
	}
	ask(t, d.Client, Call{Do: "prompt", Key: mainID, Prompt: &Prompt{Text: "Go on"}})
	mainSays(done)
	eventually(t, "the main session is asked", func() bool {
		return f.got("asks you to merge", "`add-b`", "Adds b.", "- Add b", "“Child”") == 1
	})
	mainSays(done)
	time.Sleep(300 * time.Millisecond)
	if n := f.got("asks you to merge"); n != 1 {
		t.Errorf("asked %d times", n)
	}

	// Closing.
	if r := ask(t, d.Client, Call{Do: "tree-end", Text: tree.Cwd}); r.Tree.Gone {
		t.Fatal("it went while its session is open")
	}
	ask(t, d.Client, Call{Do: "close", Key: childID})
	if r := ask(t, d.Client, Call{Do: "tree-end", Text: tree.Cwd}); r.Tree.Gone || r.Tree.Ahead != 1 || !claude.IsDir(tree.Root) {
		t.Fatalf("unmerged work: %+v", r.Tree)
	}
	run(repo, "merge", "-q", "--no-edit", "add-b")
	write(t, filepath.Join(tree.Root, "c.txt"), "c\n")
	if r := ask(t, d.Client, Call{Do: "tree-end", Text: tree.Cwd}); r.Tree.Gone || !r.Tree.Dirty {
		t.Fatalf("an uncommitted file: %+v", r.Tree)
	}
	os.Remove(filepath.Join(tree.Root, "c.txt"))
	if r := ask(t, d.Client, Call{Do: "tree-end", Text: tree.Cwd}); !r.Tree.Gone || claude.IsDir(tree.Root) {
		t.Fatalf("it is still there: %+v", r.Tree)
	}
	if got := run(repo, "branch", "--format=%(refname:short)"); got != "main" {
		t.Errorf("branches: %q", got)
	}

	// Opened again, it gets a new one in the same place.
	ask(t, d.Client, Call{Do: "open", Open: &Open{ID: childID, Setup: Setup{Cwd: tree.Cwd}}})
	if r := ask(t, d.Client, Call{Do: "tree", Text: tree.Cwd}); r.Tree.Branch != filepath.Base(tree.Root) || r.Tree.Main != mainID || r.Tree.MainRoot != repo {
		t.Errorf("%+v", r.Tree)
	}
}

func TestTreeStates(t *testing.T) {
	s := New()
	defer s.Close()
	if tree, err := s.makeTree(t.TempDir(), ""); tree != nil || err != nil {
		t.Error("no repository:", tree, err)
	}
	repo, run := gitRepo(t)
	link := filepath.Join(t.TempDir(), "link")
	os.Symlink(repo, link)
	tree, err := s.makeTree(filepath.Join(link, "app"), "")
	if err != nil || !strings.HasPrefix(tree.Cwd, link+"/") {
		t.Fatal("the project has it by another path:", tree, err)
	}
	below, err := s.makeTree(tree.Cwd, "")
	if err != nil || filepath.Dir(below.Root) != filepath.Dir(tree.Root) || below.MainBranch != tree.Branch {
		t.Errorf("a child's child: %+v %v", below, err)
	}

	// A rebase gives the same changes other commits.
	write(t, filepath.Join(tree.Root, "b.txt"), "b\n")
	run(tree.Root, "add", "-A")
	run(tree.Root, "commit", "-qm", "b")
	write(t, filepath.Join(repo, "c.txt"), "c\n")
	run(repo, "add", "-A")
	run(repo, "commit", "-qm", "c")
	if tree.look(); tree.Ahead != 1 {
		t.Errorf("%+v", tree)
	}
	run(repo, "cherry-pick", tree.Branch)
	if tree.look(); tree.Ahead != 0 {
		t.Errorf("picked: %+v", tree)
	}

	// On a branch that was not made for it, that one stays.
	run(tree.Root, "switch", "-qc", "mine")
	if got, err := s.endTree(tree.Cwd); err != nil || !got.Gone {
		t.Errorf("%+v %v", got, err)
	}
	if got := run(repo, "branch", "--list", "mine", "--format=%(refname:short)"); got != "mine" {
		t.Errorf("%q", got)
	}

	// Without any commit checked out by a branch it can't tell, so it stays.
	run(below.Root, "switch", "-q", "--detach")
	if got, err := s.endTree(below.Cwd); err != nil || got.Gone {
		t.Errorf("%+v %v", got, err)
	}
	if _, err := s.endTree(repo); err == nil {
		t.Error("the repository itself")
	}
}
