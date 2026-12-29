package server

import (
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"terminus/internal/claude"
)

// TestMoveHelper is a computer of its own for TestMove: a process with another home folder.
func TestMoveHelper(t *testing.T) {
	port := os.Getenv("TERMINUS_TEST_PORT")
	if port == "" {
		t.Skip("only for TestMove")
	}
	s := New()
	fmt.Sscan(port, &s.net.set.Port)
	l, err := ListenLocal(os.Getenv("HOME") + "/s.sock")
	if err != nil {
		t.Fatal(err)
	}
	go s.Serve(l)
	io.Copy(io.Discard, os.Stdin) // until the test ends
	l.Close()
	s.Close()
}

// house starts one. The home is short, as a socket's path has to be.
func house(t *testing.T) (home string, k *Client) {
	home, err := os.MkdirTemp("", "ct")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	if home, err = filepath.EvalSymlinks(home); err != nil { // a Mac's is behind a link, and Claude Code names folders by the real path
		t.Fatal(err)
	}
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	c := exec.Command(os.Args[0], "-test.run=^TestMoveHelper$")
	c.Env = append(os.Environ(), "HOME="+home, "TERMINUS_TEST_PORT="+fmt.Sprint(free.Addr().(*net.TCPAddr).Port), "CLAUDE_CONFIG_DIR=",
		"XDG_STATE_HOME="+home+"/state", "XDG_CONFIG_HOME="+home+"/config", "XDG_DATA_HOME="+home+"/data", "XDG_CACHE_HOME="+home+"/cache")
	free.Close()
	c.Stderr = os.Stderr
	in, _ := c.StdinPipe()
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { in.Close(); c.Wait() })
	eventually(t, "it runs", func() bool { _, err := os.Stat(home + "/s.sock"); return err == nil })
	return home, local(t, home+"/s.sock")
}

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func projectAt(home, cwd string) string {
	return filepath.Join(home, ".claude/projects", regexp.MustCompile(`[^A-Za-z0-9]`).ReplaceAllString(cwd, "-"))
}

func TestMove(t *testing.T) {
	desk, k := house(t)
	attic, ka := house(t)
	ask(t, ka, Call{Do: "network", Text: "on"})
	way := ask(t, k, Call{Do: "add-computer", Text: newLink(t, ka).String()}).Computers[0].Way

	from, to := desk+"/shop", attic+"/work/shop"
	os.MkdirAll(from+"/src", 0o700)
	os.MkdirAll(to, 0o700)
	line := func(cwd, text string) string {
		return fmt.Sprintf(`{"type":"user","cwd":%q,"uuid":"u","message":{"role":"user","content":%q}}`+"\n", cwd, text)
	}
	said := `it has "cwd":"` + from + `" in it`
	text := line(from, said) + line(from+"/src", "Second") + line(from+"ping", "Third") + strings.Repeat(line(from, strings.Repeat("long ", 1000)), 1200)
	old := projectAt(desk, from)
	put(t, old+"/"+id+".jsonl", text)
	put(t, old+"/"+id+"/subagents/agent-a.jsonl", line(from, "An agent"))
	put(t, old+"/"+id+"/tool-results/r.txt", "in "+from)
	put(t, old+"/"+id+"/tool-results/empty.txt", "")
	then := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	os.Chtimes(old+"/"+id+".jsonl", then, then)

	move := func(from, to []string, cwd string) error {
		_, err := k.Call(Call{Do: "move", Move: &Move{Session: id, From: from, To: to, Cwd: cwd}})
		return err
	}
	stays := func(why string, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%q: %v", why, err)
		}
		if now, _ := os.ReadFile(old + "/" + id + ".jsonl"); string(now) != text {
			t.Fatal("the session changed")
		}
		if _, err := os.Stat(projectAt(attic, to) + "/" + id + ".jsonl"); err == nil {
			t.Fatal("it is there too")
		}
	}
	stays("no folder", move(nil, way, attic+"/none"))
	stays("already", move(nil, nil, from))

	if _, err := k.Call(Call{Do: "open", Open: &Open{ID: id, Resume: true, Setup: Setup{Cwd: from}}}); err != nil {
		t.Fatal(err)
	}
	if err := move(nil, way, to); err != nil {
		t.Fatal(err)
	}
	now := projectAt(attic, to)
	want := line(to, said) + line(to+"/src", "Second") + line(from+"ping", "Third") + strings.Repeat(line(to, strings.Repeat("long ", 1000)), 1200)
	if got, err := os.ReadFile(now + "/" + id + ".jsonl"); err != nil || string(got) != want {
		t.Errorf("%v: %.400s", err, got)
	}
	if st, err := os.Stat(now + "/" + id + ".jsonl"); err != nil || !st.ModTime().Equal(then) {
		t.Errorf("another time: %v %v", st, err)
	}
	if got, _ := os.ReadFile(now + "/" + id + "/subagents/agent-a.jsonl"); string(got) != line(to, "An agent") {
		t.Errorf("%s", got)
	}
	if got, _ := os.ReadFile(now + "/" + id + "/tool-results/r.txt"); string(got) != "in "+from {
		t.Errorf("%s", got)
	}
	if _, err := os.Stat(now + "/" + id + "/tool-results/empty.txt"); err != nil {
		t.Error(err)
	}
	if left, _ := filepath.Glob(old + "/*.jsonl"); len(left) != 0 {
		t.Errorf("still here: %q", left)
	}
	if kept, _ := os.ReadFile(desk + "/state/terminus/moved/" + id + "/" + id + ".jsonl"); string(kept) != text {
		t.Error("what was here is not kept")
	}
	if left, _ := filepath.Glob(attic + "/state/terminus/moving/*"); len(left) != 0 {
		t.Errorf("left: %q", left)
	}
	if _, err := k.Call(Call{Do: "watch", Key: id}); err == nil {
		t.Error("it is still open here")
	}
	if _, err := ka.Call(Call{Do: "open", Open: &Open{ID: id, Setup: Setup{Cwd: to}}}); err != nil {
		t.Fatal(err)
	}
	// And back, though it was here before.
	if err := move(way, nil, from); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(old + "/" + id + ".jsonl"); string(got) != text {
		t.Error("it came back changed")
	}
	if _, err := ka.Call(Call{Do: "move-undo", Text: id}); err == nil {
		t.Error("undone what was not moved there")
	}
}

func TestMoveNot(t *testing.T) {
	f, _ := setUp(t)
	s := lastServer
	was := claude.ProjectsDir
	claude.ProjectsDir = t.TempDir()
	t.Cleanup(func() { claude.ProjectsDir = was })
	put(t, claude.ProjectsDir+"/-x/"+id+".jsonl", "{}\n")
	m, err := s.moveFiles(id)
	if err != nil {
		t.Fatal(err)
	}
	put(t, claude.ProjectsDir+"/-x/"+id+".jsonl", "{}\n{}\n")
	if err := s.moveOut(m); err == nil || !strings.Contains(err.Error(), "went on meanwhile") {
		t.Error(err)
	}
	if s.find(id) == nil {
		t.Error("it was closed")
	}
	m, _ = s.moveFiles(id)
	h := s.find(id)
	if err := h.do(&Call{Do: "start"}); err != nil {
		t.Fatal(err)
	}
	if err := h.do(&Call{Do: "prompt", Prompt: &Prompt{Key: "1", Text: "Go on"}}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "it works", func() bool { return f.got("Go on") > 0 })
	if _, err := s.moveFiles(id); err != errWorks {
		t.Error(err)
	}
	if err := s.moveOut(m); err != errWorks {
		t.Error(err)
	}
}

func TestMoveNames(t *testing.T) {
	for name, want := range map[string]bool{id + ".jsonl": true, id + "/subagents/a.jsonl": true, id: false, "other.jsonl": false, "": false,
		id + "/../x": false, id + "/../../x": false, "../" + id + ".jsonl": false, "/" + id + "/x": false, id + "//x": false} {
		if got := claude.IsSessionFile(id, name); got != want {
			t.Errorf("%q: %v", name, got)
		}
	}
	for remote, want := range map[string]string{"git@example.com:me/shop.git": "example.com/me/shop", "https://me:secret@example.com/me/shop.git": "example.com/me/shop",
		"ssh://git@example.com:22/me/shop": "example.com/me/shop", "/srv/shop.git": "/srv/shop", "": ""} {
		if got := repoName(remote); got != want {
			t.Errorf("%q: %q", remote, got)
		}
	}
}
