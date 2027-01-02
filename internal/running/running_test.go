package running

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// started runs a program that looks like a claude with a child, and writes the file of its session.
func started(t *testing.T, env ...string) (*exec.Cmd, *Session) {
	t.Helper()
	cmd := exec.Command("/bin/sh", "-c", "sleep 60 & wait")
	cmd.Env = append(os.Environ(), env...)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go cmd.Wait()
	t.Cleanup(func() { cmd.Process.Kill() })
	dir := t.TempDir() // not the user's
	data, _ := json.Marshal(file{Pid: cmd.Process.Pid, SessionID: "id-1", Cwd: "/x", StartedAt: 1000, Name: "A name", Status: "busy"})
	if err := os.WriteFile(filepath.Join(dir, strconv.Itoa(cmd.Process.Pid)+".json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	r := Reader{Dir: dir}
	r.Read()
	for range 50 {
		for _, s := range r.Read() {
			// The child is a copy of the shell for a moment, before it becomes sleep; the shell can have
			// been read before it had its command line.
			if s.Pid == cmd.Process.Pid && s.Others == 1 && strings.HasPrefix(s.Processes[0].Command, "sh -c") && strings.HasPrefix(s.Processes[1].Command, "sleep") {
				return cmd, s
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the session was not found")
	return nil, nil
}

func TestReadAndStop(t *testing.T) {
	_, s := started(t, "AWS_VAULT=some-profile")
	if s.ID != "id-1" || s.Name != "A name" || s.Status != "busy" || s.Host == "" || s.Memory <= 0 || s.CPU < 0 {
		t.Errorf("%+v", s)
	}
	if !s.AWS || s.Profile != "some-profile" {
		t.Errorf("AWS: %v %q", s.AWS, s.Profile)
	}
	if len(s.Processes) != 2 || !strings.HasPrefix(s.Processes[0].Command, "sh -c") || s.Processes[1].Command != "sleep 60" ||
		s.Processes[1].Depth != 1 || s.Processes[0].Memory+s.Processes[1].Memory != s.Memory {
		t.Errorf("%+v", s.Processes)
	}
	if s.App != Desktop { // this test's own process started it
		t.Errorf("app: %s", s.App)
	}
	later := *s
	later.start = "another"
	if err := later.Stop(false); err != nil || !s.runs() {
		t.Errorf("another process with its number was stopped: %v", err)
	}
	if err := s.Stop(false); err != nil {
		t.Fatal(err)
	}
	if s.runs() {
		t.Error("it still runs")
	}
}

func TestNoVault(t *testing.T) {
	if _, s := started(t, "AWS_VAULT=", "AWS_CONTAINER_CREDENTIALS_FULL_URI="); s.AWS {
		t.Errorf("%+v", s)
	}
	if yes, profile := inVault(map[string]string{"AWS_CONTAINER_CREDENTIALS_FULL_URI": "http://x"}); !yes || profile != "" {
		t.Error("credentials without a profile's name")
	}
}

func TestAppOf(t *testing.T) {
	all := map[int]*process{}
	add := func(pid, parent int, name string) { all[pid] = &process{pid: pid, parent: parent, name: name} }
	add(1, 0, "systemd")
	add(10, 1, "ptyxis-agent")
	add(11, 10, "zsh")
	add(12, 11, "claude")
	add(13, 12, "bash")
	add(14, 13, "claude")
	add(20, 1, "claude-desktop")
	add(21, 20, "claude")
	add(30, 1, "something")
	add(31, 30, "claude")
	add(40, 999, "claude") // whoever started it is gone
	sessions := map[int]*Session{12: {Name: "Outer"}}
	for _, c := range []struct {
		f       file
		app, in string
	}{
		{file{Pid: 12}, Terminal, "Ptyxis"},
		{file{Pid: 14}, Nested, "Outer"},
		{file{Pid: 21}, ClaudeDesktop, ""},
		{file{Pid: 31}, Terminal, ""},
		{file{Pid: 31, Entrypoint: "claude-desktop"}, ClaudeDesktop, ""},
		{file{Pid: 31, Entrypoint: "claude-vscode"}, Terminal, "VS Code"},
		{file{Pid: 31, JobID: "j"}, Background, ""},
		{file{Pid: 40}, Terminal, ""},
	} {
		if app, in := appOf(&c.f, all, sessions); app != c.app || in != c.in {
			t.Errorf("%+v: %q %q", c.f, app, in)
		}
	}
}

func TestFamily(t *testing.T) {
	p := func(pid int) *process { return &process{pid: pid} }
	children := map[int][]*process{1: {p(2), p(3)}, 2: {p(4)}, 3: {p(5)}}
	if got := family(p(1), children, map[int]*Session{1: {}, 3: {}}); len(got) != 3 || got[1].pid != 2 || got[2].pid != 4 || got[2].depth != 2 {
		t.Errorf("%d processes, want 1, 2 and 4", len(got))
	}
}

func TestCommandText(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"/usr/bin/node", "/x/server.js", "a\n  b"}, "node /x/server.js a b"},
		{[]string{"/opt/tool --all of it"}, "tool --all of it"},
		{nil, "name"},
	} {
		if got := commandText(c.args, "name"); got != c.want {
			t.Errorf("%q", got)
		}
	}
}

func BenchmarkRead(b *testing.B) {
	var r Reader
	for b.Loop() {
		r.Read()
	}
}
