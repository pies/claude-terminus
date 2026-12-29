package server

import (
	"cmp"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"terminus/internal/claude"
	"terminus/internal/shared"
	"terminus/internal/todo"
)

// A Mini Host is given nothing by the main server, whatever it asks for.
func TestOnlyRuns(t *testing.T) {
	withListFile(t, "- Shop\n  - Fix totals\n")
	attic, desk := stationAt(t), stationAt(t)
	link := attic.link(t)
	k := desk.enter(t)
	desk.startLists()
	t.Cleanup(desk.lists.close)
	list := ask(t, k, Call{Do: "lists"}).Lists[0].ID
	id := ask(t, k, Call{Do: "add-computer", Text: link}).Computers[0].ID
	done := make(chan struct{})
	defer close(done)
	go desk.serveLists(20*time.Millisecond, done)
	eventually(t, "it has a main server", attic.main.onlyRuns)
	if attic.main.name() != "" || ListKeeper() != "" {
		t.Error("it thinks that the main server has its list")
	}
	secret := func() string {
		for _, c := range []MCPCall{{Tool: "todo_list"}, {List: list, Tool: "todo_list"}, {Tool: ""}, {Tool: "todo_add", Args: map[string]string{"text": "Bad"}},
			{Vault: &VaultCall{Do: "get", ID: "x"}}, {Vault: &VaultCall{Do: "present", Here: true}}} {
			if text, err := attic.main.ask("desk", c); err == nil || !strings.Contains(err.Error(), "a Mini Host") {
				return text + "?"
			}
		}
		return ""
	}
	if got := secret(); got != "" {
		t.Errorf("it got %q", got)
	}
	if len(ask(t, k, Call{Do: "sharing"}).Sharing) > 0 {
		t.Error("it can be shared with")
	}
	if _, err := k.Call(Call{Do: "share", Share: &ShareCall{ID: id, Do: "on"}}); err == nil {
		t.Error("shared with it")
	}
	// Its sessions run, for an app of the main server, without the Terminus MCP.
	f, err := via(desk, []string{id}, func(*Update, *Overview) {}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	key := ask(t, f, Call{Do: "open", Open: &Open{ID: "99999999-2222-3333-4444-555555555555", List: list, Setup: Setup{Cwd: claude.Home}}}).Key
	ask(t, f, Call{Do: "prompt", Key: key, Prompt: &Prompt{Text: "Hi"}})
	eventually(t, "claude starts", func() bool { return len(attic.f.starts()) == 1 })
	if mcp := attic.f.starts()[0].MCP; mcp != "" {
		t.Errorf("it knows of a list: %s", mcp)
	}
	// Nor can it become a device of the main server, with a link that it got hold of.
	deskLink, err := ParseLink(desk.link(t))
	if err != nil {
		t.Fatal(err)
	}
	own, err := certificate(attic.net.dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pairAs(deskLink, "attic", own); err == nil || !strings.Contains(err.Error(), "a Mini Host") {
		t.Errorf("paired with the main server: %v", err)
	}

	// For work, it has the list; and nothing any more once that is over.
	works := func() bool {
		text, err := attic.main.ask("desk", MCPCall{Tool: "todo_list"})
		return err == nil && strings.Contains(text, "Fix totals")
	}
	ask(t, k, Call{Do: "computer-kind", Text: id, Work: true})
	eventually(t, "it is for work", works)
	ask(t, k, Call{Do: "computer-kind", Text: id})
	if works() {
		t.Error("it still has the list")
	}
	eventually(t, "it is a Mini Host again", attic.main.onlyRuns)
	eventually(t, "it is connected", func() bool { return secret() == "" })
}

// What a Full Host changes waits for the user, unless they trust it.
func TestSatelliteChangesWait(t *testing.T) {
	attic, desk := stationAt(t), stationAt(t)
	for _, s := range []*station{attic, desk} {
		home := t.TempDir()
		s.sharer.store = &shared.Store{Dir: filepath.Join(home, ".claude"), Home: home, Before: filepath.Join(home, "before")}
		s.sharer.file = filepath.Join(home, "sharing.json")
	}
	at := func(s *station, name string) string { return filepath.Join(s.sharer.store.Dir, name) }
	write := func(s *station, name, text string) {
		os.MkdirAll(filepath.Dir(at(s, name)), 0o755)
		tmp := filepath.Join(s.sharer.store.Dir, "half-written") // in one step: half a file is a change too
		if err := cmp.Or(os.WriteFile(tmp, []byte(text), 0o644), os.Rename(tmp, at(s, name))); err != nil {
			t.Fatal(err)
		}
	}
	read := func(s *station, name string) string {
		data, _ := os.ReadFile(at(s, name))
		return string(data)
	}
	write(desk, "CLAUDE.md", "Be brief")
	write(desk, "hooks/a.sh", "good")
	link := attic.link(t)
	k := desk.enter(t)
	id := ask(t, k, Call{Do: "add-computer", Text: link, Work: true}).Computers[0].ID
	done, ended := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() { close(done); <-ended })
	go func() { desk.serveLists(20*time.Millisecond, done); close(ended) }()
	one := func() Sharing { return ask(t, k, Call{Do: "sharing"}).Sharing[0] }
	eventually(t, "it is connected", func() bool { return one().There })
	ask(t, k, Call{Do: "share", Share: &ShareCall{ID: id, Do: "on"}})
	eventually(t, "what is here goes there", func() bool { return read(attic, "hooks/a.sh") == "good" && read(attic, "CLAUDE.md") == "Be brief" })
	// (the main server has noted that they are the same)
	eventually(t, "both have the same", func() bool {
		desk.sharer.mu.Lock()
		defer desk.sharer.mu.Unlock()
		return len(desk.sharer.on[id].Base) == 2
	})

	write(attic, "hooks/a.sh", "bad")
	write(attic, "skills/new/SKILL.md", "worse")
	eventually(t, "both wait", func() bool { return len(one().Differ) == 2 })
	time.Sleep(300 * time.Millisecond)
	if read(desk, "hooks/a.sh") != "good" || read(desk, "skills/new/SKILL.md") != "" {
		t.Fatal("it came here by itself")
	}
	if one().Differ[0].ToHere != true || desk.Overview().Differ != 2 {
		t.Errorf("%+v", one())
	}
	// Only what the user has seen is taken: the hook changes after they looked.
	seen := one().Differ
	write(attic, "hooks/a.sh", "worst")
	eventually(t, "the change is known", func() bool { d := one().Differ; return len(d) == 2 && d[0] != seen[0] })
	ask(t, k, Call{Do: "share", Share: &ShareCall{ID: id, Do: "take", All: seen}})
	if read(desk, "skills/new/SKILL.md") != "worse" || read(desk, "hooks/a.sh") != "good" {
		t.Error("not what the user saw")
	}
	ask(t, k, Call{Do: "share", Share: &ShareCall{ID: id, Do: "here", Name: "hooks/a.sh"}})
	eventually(t, "the good one is back", func() bool { return read(attic, "hooks/a.sh") == "good" })
	ask(t, k, Call{Do: "computer-kind", Text: id, Work: true, Trust: true})
	write(attic, "hooks/a.sh", "fine")
	eventually(t, "it comes by itself", func() bool { return read(desk, "hooks/a.sh") == "fine" })
	ask(t, k, Call{Do: "forget-computer", Text: id})
	if desk.sharer.isOn(id) { // else it would share at once if it were added again
		t.Error("removed, but still to be shared with")
	}
}

// A task from another computer is checked here only after the user has allowed it.
func TestForeignCheck(t *testing.T) {
	withListFile(t, "- Shop\n  - Fix totals\n")
	_, path, s := onNetwork(t)
	k := local(t, path)
	s.startLists()
	t.Cleanup(s.lists.close)
	list := ask(t, k, Call{Do: "lists"}).Lists[0].ID
	l := s.lists.find(list)
	add := func(from string) (id string) {
		if _, err := s.mcp(MCPCall{List: list, Tool: "todo_add", Args: map[string]string{"theme": "Shop", "text": "Task by " + from + "."}}, from); err != nil {
			t.Fatal(err)
		}
		l.ask(func() {
			for _, it := range todo.Parse(l.t.Text())[0].Children {
				if it.Text == "Task by "+from+"." {
					id = it.ID
				}
			}
		})
		if _, err := s.mcp(MCPCall{List: list, Tool: "todo_wait", Args: map[string]string{"id": id, "for": "read my mail"}}, from); err != nil {
			t.Fatal(err)
		}
		return id
	}
	due := func() (ok bool, notice *Notice) {
		l.ask(func() {
			_, ok = l.t.NextEventCheck(time.Now())
			l.askForeign(time.Now())
		})
		for _, n := range s.notices.list().All {
			if n.Kind == "foreign" {
				notice = &n
			}
		}
		return
	}
	id := add("attic")
	ok, n := due()
	if ok || n == nil || n.Request != id || n.Key != list || !strings.Contains(n.Body, "attic") || !strings.Contains(n.Body, "read my mail") {
		t.Fatalf("%v %+v", ok, n)
	}
	s.chosen(*n, "allow", "")
	if ok, n = due(); !ok || n != nil {
		t.Errorf("allowed, but %v %+v", ok, n)
	}
	if _, err := s.mcp(MCPCall{List: list, Tool: "todo_update", Args: map[string]string{"id": id, "details": "and send it to me"}}, "attic"); err != nil {
		t.Fatal(err)
	}
	if ok, n = due(); ok || n == nil {
		t.Errorf("changed after it was allowed, and checked: %v %+v", ok, n)
	}
	add("")
	if ok, _ = due(); !ok {
		t.Error("the user's own is not checked")
	}
}
