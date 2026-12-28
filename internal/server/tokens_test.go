package server

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"claude-terminus/internal/claude"
)

// Claude on another computer uses the login that the main server lends, for as long as it does.
func TestLentLogin(t *testing.T) {
	attic, desk := stationAt(t), stationAt(t)
	link := attic.link(t)
	k := desk.enter(t)
	desk.tokens.check = func(s string) error {
		if strings.HasSuffix(s, "bad") {
			return errors.New("Claude doesn't take it")
		}
		return nil
	}
	first, second := "sk-ant-oat01-"+strings.Repeat("a", 40), "sk-ant-oat01-"+strings.Repeat("b", 40)
	for _, wrong := range []string{"", "sk-ant-api03-" + strings.Repeat("a", 40), first + "bad"} {
		if _, err := k.Call(Call{Do: "claude-token", Text: "check", Code: wrong}); err == nil {
			t.Errorf("kept %q", wrong)
		}
	}
	r := ask(t, k, Call{Do: "claude-token", Text: "check", Code: first[:20] + "\n  " + first[20:]})
	if len(r.Tokens) != 1 || r.Tokens[0].Ends().Before(time.Now().Add(360*24*time.Hour)) || desk.tokens.of("") != first {
		t.Errorf("%+v", r.Tokens)
	}
	if st, err := os.Stat(desk.tokens.file); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("%v %v", st, err)
	}
	if (&Call{Do: "claude-token"}).fromDevice() == nil {
		t.Error("a device can change the tokens")
	}
	id := ask(t, k, Call{Do: "add-computer", Text: link}).Computers[0].ID
	done := make(chan struct{})
	defer close(done)
	go desk.serveLists(20*time.Millisecond, done)
	go attic.serveLists(20*time.Millisecond, done)
	eventually(t, "it is connected", attic.main.onlyRuns)
	f, err := via(desk, []string{id}, func(*Update, *Overview) {}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	const session = "99999999-2222-3333-4444-555555555555"
	key := ask(t, f, Call{Do: "open", Open: &Open{ID: session, Setup: Setup{Cwd: claude.Home}}}).Key
	started := func(n int, token string) {
		t.Helper()
		eventually(t, "claude starts", func() bool { return len(attic.f.starts()) == n })
		has := ""
		for _, kv := range attic.f.starts()[n-1].Env {
			if v, ok := strings.CutPrefix(kv, claude.TokenEnv); ok {
				has = v
			}
		}
		if has != token {
			t.Errorf("start %d has the token %q", n, has)
		}
	}
	h := attic.find(key)
	restart := func() { // it is idle then
		h.mu.Lock()
		defer h.mu.Unlock()
		h.s.Busy = false
		h.reload(nil, true)
	}
	ask(t, f, Call{Do: "prompt", Key: key, Prompt: &Prompt{Text: "Hi"}})
	started(1, "")
	lends := func(token string) {
		eventually(t, "it has the token", func() bool { return attic.main.lentLogin() == token })
	}
	ask(t, k, Call{Do: "computer-kind", Text: id, Use: &Use{Lends: true}})
	lends(first)
	restart()
	started(2, first)
	ask(t, k, Call{Do: "claude-token", Text: "check", Code: second})
	lends(second)
	restart()
	started(3, second)

	// It is nowhere in its files.
	filepath.WalkDir(attic.dir, func(path string, d os.DirEntry, err error) error {
		if data, _ := os.ReadFile(path); strings.Contains(string(data), "sk-ant-oat") {
			t.Error("the token is in", path)
		}
		return nil
	})
	if s := attic.Overview(); slices.ContainsFunc(s.Sessions, func(o *State) bool { return strings.Contains(o.Title, "sk-ant") }) {
		t.Error("it shows")
	}
	ask(t, k, Call{Do: "computer-kind", Text: id, Use: &Use{}})
	lends("")
	ask(t, k, Call{Do: "computer-kind", Text: id, Use: &Use{Lends: true}})
	lends(second)
	attic.net.remove(attic.net.state().Devices[0].ID) // there, the user removes the main server
	lends("")
}
