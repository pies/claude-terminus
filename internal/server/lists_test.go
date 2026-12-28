package server

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/todo"
)

// listHolder is a client with a copy of a list, as an app has it.
type listHolder struct {
	*Client
	id   string
	mu   sync.Mutex
	copy *todo.Compiler
	all  todo.Parts
	told []todo.Event
	out  []todo.Action
}

func newHolder(t *testing.T) *listHolder {
	h := &listHolder{all: todo.Parts{}}
	c, err := todo.NewCopy(func(a todo.Action) { h.out = append(h.out, a) })
	if err != nil {
		t.Fatal(err)
	}
	h.copy = c
	return h
}

func (h *listHolder) news(u *Update, _ *Overview) {
	if u == nil || u.List == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if e := u.List.Event; e != nil {
		h.told = append(h.told, *e)
	}
	for k, v := range u.List.Parts {
		h.all[k] = v
	}
	h.copy.Take(h.all, u.List.Parts)
}

// with runs f on the copy and has the server do what it did.
func (h *listHolder) with(t *testing.T, f func(c *todo.Compiler)) {
	t.Helper()
	h.mu.Lock()
	f(h.copy)
	out := h.out
	h.out = nil
	h.mu.Unlock()
	for _, a := range out {
		ask(t, h.Client, Call{Do: "list-do", Key: h.id, Action: &a})
	}
}

func (h *listHolder) has(what string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return strings.Contains(h.copy.Text(), what)
}

func (h *listHolder) check() (k todo.Check) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.copy.State.Checks) > 0 {
		k = h.copy.State.Checks[0]
	}
	return k
}

func withListFile(t *testing.T, text string) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("TERMINUS_NO_FEED", "1")
	t.Setenv("SHELL", "/bin/false") // updates ask no real Claude
	t.Setenv("TERMINUS_KEEP_RUNNING", "")
	home := claude.Home
	claude.Home = dir
	t.Cleanup(func() { claude.Home = home })
	target := filepath.Join(dir, "todo-claude.md")
	os.WriteFile(target, []byte(text), 0o600)
	os.MkdirAll(filepath.Join(dir, "claude-terminus"), 0o700)
	if err := writeJSON(filepath.Join(dir, "claude-terminus", "todo.json"), map[string]string{
		"source": filepath.Join(dir, "todo.md"), "target": target}); err != nil {
		t.Fatal(err)
	}
}

func TestLists(t *testing.T) {
	withListFile(t, "- Shop\n  - Fix totals SHOP-12\n  - Call the bank\n")
	f, path, s := onNetwork(t)
	s.startLists() // without an app: the one in todo.json
	t.Cleanup(s.lists.close)

	app := newHolder(t)
	var err error
	app.Client = local(t, path)
	if !app.Lists {
		t.Error("the server doesn't say that it keeps lists")
	}
	app.Close()
	app.Client = nil
	again := newHolder(t)
	c := local(t, path)
	ask(t, c, Call{Do: "network", Text: "on"})
	r, err := Pair(newLink(t, c), "phone")
	if err != nil {
		t.Fatal(err)
	}
	// Two devices have copies of the same list.
	phone, pad := again, newHolder(t)
	for _, h := range []*listHolder{phone, pad} {
		if h.Client, err = r.Connect(h.news, func() {}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(h.Close)
		all := ask(t, h.Client, Call{Do: "lists"}).Lists
		if len(all) != 1 || all[0].Open != 2 || all[0].Project != "" {
			t.Fatalf("%+v", all)
		}
		h.id = ask(t, h.Client, Call{Do: "list", Key: all[0].ID}).Key
		eventually(t, "the list comes", func() bool { return h.has("Fix totals") })
	}
	if _, err := phone.Call(Call{Do: "list", For: &ListFor{File: "/etc/passwd", Project: "x"}}); err == nil {
		t.Error("a device named a file")
	}
	phone.with(t, func(c *todo.Compiler) { c.Add("Buy flour") })
	if !phone.has("Buy flour") {
		t.Error("what came of it was not there with the answer")
	}
	eventually(t, "the other copy has it", func() bool { return pad.has("Buy flour") })

	// A check runs in the server, asks, and says what it found.
	var fix *todo.Item
	phone.with(t, func(c *todo.Compiler) {
		fix = todo.Parse(c.Text())[1].Children[0]
		c.RunCheck(c.ResolveNow(fix, time.Now()))
	})
	eventually(t, "it runs", func() bool { return len(f.starts()) == 1 && pad.check().State == "running" })
	id := pad.check().Session
	if o := f.starts()[0]; o.Model != checkModel || o.Mode != "auto" || o.SessionID != id || !strings.Contains(o.MCP, "todo-claude.md") {
		t.Errorf("%+v", o)
	}
	h := s.find(id)
	h.mu.Lock()
	if !h.state().Check {
		t.Error("its session doesn't say that it is a check")
	}
	h.mu.Unlock()
	eventually(t, "it is told", func() bool { return f.got("SHOP-12", todo.LookOnly[:20]) == 1 })
	f.says(t, `{"type":"control_request","request_id":"p1","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"ls"}}}`)
	eventually(t, "it waits", func() bool { return pad.check().State == "waiting" && pad.check().Asks })
	pad.with(t, func(c *todo.Compiler) { c.AllowCheck(id) })
	eventually(t, "it was allowed", func() bool { return f.got("p1", "allow") == 1 })
	f.says(t, `{"type":"assistant","message":{"id":"m1","content":[{"type":"text","text":"I looked.\n\nResult: Done. It is live."}]}}`)
	f.says(t, `{"type":"result","subtype":"success"}`)
	eventually(t, "it is done, and so is the task", func() bool { return phone.check().State == "done" && phone.has("+ Fix totals") })
	eventually(t, "its session closes", func() bool { return s.find(id) == nil })

	// Nobody is there when something happens: the first who comes is told.
	bank := ""
	phone.with(t, func(c *todo.Compiler) {
		bank = todo.Parse(c.Text())[1].Children[1].ID
		c.SetEvent(bank, time.Now().Add(-time.Minute), "", "", "")
	})
	phone.Close()
	pad.Close()
	l := s.lists.find(phone.id)
	eventually(t, "nobody is there", func() bool {
		n := -1
		l.ask(func() { n = len(l.watchers) })
		return n == 0
	})
	l.ask(l.look)
	late := newHolder(t)
	if late.Client, err = r.Connect(late.news, func() {}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(late.Close)
	ask(t, late.Client, Call{Do: "list", Key: phone.id})
	eventually(t, "it is told", func() bool {
		late.mu.Lock()
		defer late.mu.Unlock()
		return len(late.told) == 1 && late.told[0].Item == bank
	})
	if h := ask(t, late.Client, Call{Do: "list-history", Key: phone.id, Text: bank}).History; len(h) == 0 {
		t.Error("no history")
	}
}

// With an app, the server has the lists that it asked for, and those of open projects after a restart.
func TestListsOfApp(t *testing.T) {
	withListFile(t, "- Mine\n")
	_, path, s := onNetwork(t)
	dir := claude.Home
	own := filepath.Join(dir, "shop.md")
	os.WriteFile(filepath.Join(dir, "shop-claude.md"), []byte("- Of the shop\n"), 0o600)
	state := func(text string) {
		os.MkdirAll(filepath.Join(claude.StateHome(), "claude-terminus"), 0o700)
		os.WriteFile(filepath.Join(claude.StateHome(), "claude-terminus", "state.json"), []byte(text), 0o600)
	}
	open := `{"keepRunning":true,"windows":[{"project":{"name":"Shop","folder":"/","todo":"` + own + `","sessions":["s1"]}}]}`
	state(open)
	s.startLists()
	if n := len(s.lists.each()); n != 0 {
		t.Error("lists that nobody asked for", n)
	}
	k := local(t, path)
	ask(t, k, Call{Do: "list", For: &ListFor{}})
	id := ask(t, k, Call{Do: "list", For: &ListFor{Project: "Shop", Folder: "/", File: own, Account: "work"}}).Key
	if len(ask(t, k, Call{Do: "lists"}).Lists) != 2 {
		t.Error("not both lists")
	}
	l := s.lists.find(id)
	l.ask(func() {
		if s := l.scope(); !s.Yes["s1"] || l.t.Account() != "work" || l.t.Folder != "/" {
			t.Errorf("%+v", s)
		}
	})
	s.lists.close()

	s.startLists()
	if n := len(s.lists.each()); n != 2 {
		t.Error("after a restart", n)
	}
	s.lists.close()
	state(strings.Replace(open, "todo", "x", 1)) // the project has no list of its own now
	s.startLists()
	if all := s.lists.each(); len(all) != 1 || all[0].asked.File != "" {
		t.Error("the list of a closed project", len(all))
	}
	s.lists.close()
	state(`{"windows":[]}`) // the app runs its sessions itself, and has the lists
	s.startLists()
	if n := len(s.lists.each()); n != 0 {
		t.Error("lists of the app", n)
	}
	s.lists.close()
	if _, err := local(t, path).Call(Call{Do: "list", Key: id}); err == nil || errors.Is(err, ErrLost) {
		t.Error(err)
	}
}
