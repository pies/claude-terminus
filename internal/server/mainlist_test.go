package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"terminus/internal/claude"
	"terminus/internal/todo"
)

// The desk is the main server and has the list; the attic was added to it.
func TestMainList(t *testing.T) {
	withListFile(t, "- Shop\n  - Fix totals\n")
	attic, desk := stationAt(t), stationAt(t)
	link := attic.link(t)
	attic.startLists()
	t.Cleanup(attic.lists.close)
	if text, err := attic.mcp(MCPCall{Tool: "todo_list"}, ""); err != nil || !strings.Contains(text, "Fix totals") {
		t.Errorf("alone, it has a list of its own: %q %v", text, err)
	}
	os.WriteFile(filepath.Join(claude.Home, "todo-claude.md"), []byte("- Shop\n  - Fix totals\n"), 0o600) // the attic took it
	k := desk.enter(t)
	desk.startLists()
	t.Cleanup(desk.lists.close)
	list := ask(t, k, Call{Do: "lists"}).Lists[0].ID
	ask(t, k, Call{Do: "add-computer", Text: link, Work: true})
	hold := func() (stop func()) {
		done := make(chan struct{})
		go desk.serveLists(20*time.Millisecond, done)
		return func() { close(done) }
	}
	stop := hold()
	connected := func() bool {
		attic.main.mu.Lock()
		defer attic.main.mu.Unlock()
		return attic.main.k != nil
	}
	eventually(t, "the attic knows who has the list", func() bool { return connected() && attic.main.name() == hostName() })
	eventually(t, "it keeps none", func() bool { return len(attic.lists.each()) == 0 })

	// A session in the attic, for a project's list on the desk.
	f, err := via(desk, []string{ask(t, k, Call{Do: "computers"}).Computers[0].ID}, func(*Update, *Overview) {}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	const id = "99999999-2222-3333-4444-555555555555"
	key := ask(t, f, Call{Do: "open", Open: &Open{ID: id, List: list, Setup: Setup{Cwd: claude.Home}}}).Key
	ask(t, f, Call{Do: "prompt", Key: key, Prompt: &Prompt{Text: "Hi"}})
	eventually(t, "claude starts", func() bool { return len(attic.f.starts()) == 1 })
	var c struct {
		MCP map[string]struct{ Env map[string]string } `json:"mcpServers"`
	}
	json.Unmarshal([]byte(attic.f.starts()[0].MCP), &c)
	env := c.MCP["terminus"].Env
	if env[todo.EnvList] != list || env[todo.EnvSession] != id || env["CLAUDE_TERMINUS_SERVER"] == "" {
		t.Errorf("%+v", env)
	}

	// Its tools work on the desk's list, by way of the attic's socket, and know its task.
	tool := func(name string, args map[string]string) (string, error) {
		return AskMCP(attic.path, list, id, name, args)
	}
	if said, err := tool("todo_add", map[string]string{"theme": "Shop", "text": "Order boxes"}); err != nil {
		t.Fatal(said, err)
	}
	l := desk.lists.find(list)
	l.ask(func() {
		if !strings.Contains(l.t.Text(), "Order boxes") {
			t.Errorf("%q", l.t.Text())
		}
		l.t.LinkSession(todo.Parse(l.t.Text())[0].Children[0].ID, id)
	})
	if text, err := tool("", nil); err != nil || !strings.Contains(text, "Fix totals") {
		t.Errorf("its instructions: %q %v", text, err)
	}
	if _, err := tool("todo_done", nil); err != nil {
		t.Error(err)
	}
	l.ask(func() {
		if !strings.Contains(l.t.Text(), "+ Fix totals") {
			t.Errorf("%q", l.t.Text())
		}
	})
	if _, err := tool("todo_get", map[string]string{"id": "nope"}); err == nil || !strings.Contains(err.Error(), "no item") {
		t.Errorf("an error there: %v", err)
	}
	if _, err := attic.lists.open(ListFor{}); err == nil || !strings.Contains(err.Error(), "main server") {
		t.Errorf("a second list: %v", err)
	}

	// Without the main server the tools say so, and go on once it is back.
	stop()
	eventually(t, "the main server is gone", func() bool { return !connected() })
	if _, err := tool("todo_list", nil); err == nil || !strings.Contains(err.Error(), "not connected") {
		t.Errorf("%v", err)
	}
	defer hold()()
	eventually(t, "it is back", connected)
	if text, err := tool("todo_list", nil); err != nil || !strings.Contains(text, "Order boxes") {
		t.Errorf("%q %v", text, err)
	}

	// Forgotten by it, the attic is on its own again.
	ask(t, k, Call{Do: "forget-computer", Text: ask(t, k, Call{Do: "computers"}).Computers[0].ID})
	eventually(t, "the attic is on its own", func() bool { return attic.main.name() == "" })
}

// A main server doesn't become another one's.
func TestTwoMainServers(t *testing.T) {
	attic, desk, laptop := stationAt(t), stationAt(t), stationAt(t)
	link := attic.link(t)
	ask(t, desk.enter(t), Call{Do: "add-computer", Text: link, Work: true})
	link = desk.link(t)
	ask(t, laptop.enter(t), Call{Do: "add-computer", Text: link, Work: true})
	done := make(chan struct{})
	var loops sync.WaitGroup
	defer func() { close(done); loops.Wait() }() // not into the next test
	loops.Go(func() { laptop.serveLists(20*time.Millisecond, done) })
	loops.Go(func() { desk.serveLists(20*time.Millisecond, done) })
	eventually(t, "the attic has a main server", func() bool { return attic.main.name() != "" })
	time.Sleep(200 * time.Millisecond)
	if n := desk.main.name(); n != "" {
		t.Error("the desk's list is on", n)
	}
}
