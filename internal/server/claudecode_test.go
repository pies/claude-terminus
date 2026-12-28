package server

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"claude-terminus/internal/claude"
)

// aClaude stands in for an installed Claude Code. "claude update" installs next.
type aClaude struct {
	mu         sync.Mutex
	path, have string
	next       string
}

func claudeAt(t *testing.T, s *Server, have, next string) *aClaude {
	a := &aClaude{path: filepath.Join(t.TempDir(), "claude"), next: next}
	a.install(have)
	s.code.program = func() string { return a.path }
	s.code.version = func() string { a.mu.Lock(); defer a.mu.Unlock(); return a.have }
	s.code.latest = func() (string, error) { return "2.1.10", nil }
	s.code.update = func() (string, error) {
		if a.next == "" {
			return "npm: no permission", errors.New("exit status 1")
		}
		a.install(a.next)
		return "", nil
	}
	return a
}

func (a *aClaude) install(v string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.have = v
	os.WriteFile(a.path, []byte(v+strings.Repeat(" ", len(v))), 0o700)
}

func says(s *Server) string {
	var out []string
	for _, c := range s.code.list().All {
		out = append(out, fmt.Sprintf("%s %s>%s old %d", cmp.Or(c.Computer, "here"), c.Have, c.Out, c.Old))
	}
	return strings.Join(out, "; ")
}

// The desk is the main server: it updates the attic's Claude Code as well as its own.
func TestClaudeUpdates(t *testing.T) {
	attic, desk := stationAt(t), stationAt(t)
	link := attic.link(t)
	k := desk.enter(t)
	desk.startLists()
	t.Cleanup(desk.lists.close)
	claudeAt(t, desk.Server, "2.1.10", "")
	there := claudeAt(t, attic.Server, "2.1.9", "2.1.10")
	attic.code.look()
	ask(t, k, Call{Do: "add-computer", Text: link})
	name := ask(t, k, Call{Do: "computers"}).Computers[0].Name
	done := make(chan struct{})
	defer close(done)
	go desk.serveLists(20*time.Millisecond, done)
	eventually(t, "the desk knows the attic's", func() bool { return strings.Contains(says(desk.Server), name+" 2.1.9>2.1.10 old 0") })

	f, err := via(desk, []string{ask(t, k, Call{Do: "computers"}).Computers[0].ID}, func(*Update, *Overview) {}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	key := ask(t, f, Call{Do: "open", Open: &Open{ID: "99999999-2222-3333-4444-555555555555", Setup: Setup{Cwd: claude.Home}}}).Key
	ask(t, f, Call{Do: "prompt", Key: key, Prompt: &Prompt{Text: "Hi"}})
	eventually(t, "claude starts", func() bool { return len(attic.f.starts()) == 1 })
	text := ask(t, k, Call{Do: "claude-update", Text: name}).Text
	if text != "Claude Code is now 2.1.10. Sessions reload to use the new version once Claude is done in them" {
		t.Error(text)
	}
	eventually(t, "the attic's is new", func() bool { return strings.Contains(says(desk.Server), name+" 2.1.10> old 0") })
	attic.f.says(t, `{"type":"result","subtype":"success","result":"Hello"}`)
	eventually(t, "its session starts again", func() bool { return len(attic.f.starts()) == 2 })

	// Something else updates it: the session runs the one before, until the user says so.
	h := attic.find(key)
	eventually(t, "it is idle", func() bool { h.mu.Lock(); defer h.mu.Unlock(); return !h.starting && !h.inUse() })
	there.install("2.1.11 ")
	there.have = "2.1.11"
	attic.code.look()
	eventually(t, "one is old", func() bool { return strings.Contains(says(desk.Server), name+" 2.1.11> old 1") })
	if text := ask(t, k, Call{Do: "claude-renew", Text: name}).Text; text != "Sessions were reloaded to use the new version" {
		t.Error(text)
	}
	eventually(t, "it starts again", func() bool { return len(attic.f.starts()) == 3 })
	eventually(t, "none is old", func() bool { return strings.Contains(says(desk.Server), name+" 2.1.11> old 0") })

	// It fails, and says why.
	if _, err := k.Call(Call{Do: "claude-update"}); err == nil || err.Error() != "npm: no permission" {
		t.Error(err)
	}
	if desk.code.updating() {
		t.Error("it isn't updating any more")
	}
	if _, err := k.Call(Call{Do: "claude-update", Text: "cellar"}); err == nil {
		t.Error("there is no such computer")
	}
}
