package todo

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMCP(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	os.MkdirAll(filepath.Join(dir, "config", "claude-terminus"), 0o700)
	target := filepath.Join(dir, "notes-claude.md")
	os.WriteFile(filepath.Join(dir, "config", "claude-terminus", "todo.json"), []byte(`{"target":"`+target+`","source":"`+filepath.Join(dir, "notes.md")+`"}`), 0o600)
	os.WriteFile(target, []byte("- Shop\n  - Fix totals | wrong by a cent\n"), 0o644)
	c := NewCompiler(LoadConfig())
	c.Changed, c.Post, c.After = func() {}, func(f func()) { f() }, func(time.Duration, func()) {}
	task := Parse(c.Text())[0].Children[0].ID
	c.LinkSession(task, "sess-1")

	t.Setenv(EnvSession, "sess-1")
	t.Setenv(EnvList, target)
	calls := []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"todo_update","arguments":{"details":"off by rounding; fix in review"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"todo_add","arguments":{"text":"Add a receipt printer","theme":"shop"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"todo_add","arguments":{"text":"Call the bakery","theme":"Garden"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"todo_done","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"todo_done","arguments":{"id":"zzzz"}}}`,
		`{"jsonrpc":"2.0","id":8,"method":"nothing"}`,
	}
	var out strings.Builder
	if err := MCP(strings.NewReader(strings.Join(calls, "\n")+"\n"), &out, dir); err != nil {
		t.Fatal(err)
	}
	var replies []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var r map[string]any
		if err := json.Unmarshal([]byte(l), &r); err != nil {
			t.Fatal(l)
		}
		replies = append(replies, r)
	}
	if len(replies) != 8 { // none for the notification
		t.Fatalf("%d replies:\n%s", len(replies), out.String())
	}
	text := func(n int) string {
		r := replies[n]["result"].(map[string]any)
		return r["content"].([]any)[0].(map[string]any)["text"].(string)
	}
	if got := replies[0]["result"].(map[string]any)["instructions"].(string); !strings.Contains(got, "^"+task) || !strings.Contains(got, "Fix totals") {
		t.Errorf("instructions: %s", got)
	}
	if tools := replies[1]["result"].(map[string]any)["tools"].([]any); len(tools) != 6 {
		t.Errorf("tools: %v", tools)
	}
	if !strings.Contains(text(4), "Added on top") || !strings.Contains(text(6), "no item") || replies[6]["result"].(map[string]any)["isError"] != true {
		t.Errorf("%s | %s", text(4), text(6))
	}
	if replies[7]["error"] == nil {
		t.Error("no error for an unknown method")
	}
	a := c.MCPActivity(time.Now().Add(-time.Minute))
	if len(a.Sessions) != 0 || len(a.Calls) != 4 || a.Calls[0].Tool != "todo_done" || a.Calls[0].Item != task || a.Calls[0].What != "Fix totals" || a.Calls[3].Tool != "todo_update" {
		t.Errorf("%+v", a)
	}
	c.store.serverStarted(os.Getpid(), "sess-2")
	c.store.serverStarted(999999999, "gone")
	if a := c.MCPActivity(time.Now()); len(a.Sessions) != 1 || a.Sessions[0] != "sess-2" {
		t.Errorf("%+v", a.Sessions)
	}
	got := c.Text()
	for _, want := range []string{"  + Fix totals | off by rounding; fix in review ^" + task, "  - Add a receipt printer ^", "- Call the bakery ^"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
}

func TestMCPOrigin(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	os.MkdirAll(filepath.Join(dir, "config", "claude-terminus"), 0o700)
	target := filepath.Join(dir, "notes-claude.md")
	os.WriteFile(filepath.Join(dir, "config", "claude-terminus", "todo.json"), []byte(`{"target":"`+target+`","source":"`+filepath.Join(dir, "notes.md")+`"}`), 0o600)
	os.WriteFile(target, []byte("- Shop\n  - Fix totals\n"), 0o644)
	c := NewCompiler(LoadConfig())
	c.Changed, c.Post, c.After = func() {}, func(f func()) { f() }, func(time.Duration, func()) {}
	t.Setenv(EnvList, target)
	t.Setenv(EnvSession, "")
	run := func(calls ...string) string {
		var out strings.Builder
		if err := MCP(strings.NewReader(strings.Join(calls, "\n")+"\n"), &out, dir); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	run(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"todo_add","arguments":{"text":"Check the refunds","theme":"Shop","from":"Marek","via":"Slack","link":"https://slack.example/p1"}}}`)
	var id string
	for _, it := range Parse(c.Text())[0].Children {
		if strings.HasPrefix(it.Text, "Check the refunds") {
			id = it.ID
		}
	}
	if got := c.Origins()[id]; got.Label() != "from Marek via Slack" || got.Link != "https://slack.example/p1" {
		t.Fatalf("%q %+v", id, got)
	}
	out := run(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"todo_update","arguments":{"id":"`+id+`","via":"email"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"todo_list","arguments":{}}}`)
	if !strings.Contains(out, `Check the refunds (from Marek via email: https://slack.example/p1) ^`+id) {
		t.Error(out)
	}
	run(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"todo_update","arguments":{"id":"` + id + `","from":"","via":"","link":""}}}`)
	if _, ok := c.Origins()[id]; ok {
		t.Error("origin not taken away")
	}
	out = run(`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"todo_add","arguments":{"text":"Ask the bank","parent":"^` + id + `"}}}`)
	if !strings.Contains(out, "Added, as ^") || !strings.Contains(c.Text(), "Check the refunds ^"+id+"\n    - Ask the bank ^") {
		t.Error(out, c.Text())
	}
	if out = run(`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"todo_add","arguments":{"text":"x","parent":"zzzz"}}}`); !strings.Contains(out, "no item has the ID zzzz") {
		t.Error(out)
	}
}

func TestHistory(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	os.MkdirAll(filepath.Join(dir, "config", "claude-terminus"), 0o700)
	target := filepath.Join(dir, "notes-claude.md")
	os.WriteFile(filepath.Join(dir, "config", "claude-terminus", "todo.json"), []byte(`{"target":"`+target+`"}`), 0o600)
	os.WriteFile(target, []byte("- Shop\n  - Fix totals\n\n- Home\n  - Plants\n"), 0o644)
	c := NewCompiler(LoadConfig())
	c.Changed, c.Post, c.After = func() {}, func(f func()) { f() }, func(time.Duration, func()) {}
	items := Parse(c.Text())
	task := items[0].Children[0]
	if err := c.EditItem(task.ID, "Fix totals | off by a cent", "Shop", "Home", Origin{Who: "Marek", Via: "Slack"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvList, target)
	t.Setenv(EnvSession, "sess-9")
	var out strings.Builder
	MCP(strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"todo_done","arguments":{"id":"`+task.ID+`"}}}`+"\n"+
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"todo_get","arguments":{"id":"`+task.ID+`"}}}`+"\n"), &out, dir)
	var whats []string
	for _, h := range c.History(task.ID) {
		whats = append(whats, h.Who+": "+h.What)
	}
	want := []string{"you: changed: Fix totals | off by a cent", "you: moved under “Home”", "you: from Marek via Slack", "session:sess-9: ticked"}
	if strings.Join(whats, "\n") != strings.Join(want, "\n") {
		t.Errorf("%q", whats)
	}
	for _, w := range []string{"+ Fix totals | off by a cent ^" + task.ID, "Theme: Home", "Where it came from: from Marek via Slack", "session:sess-9: ticked"} {
		if !strings.Contains(out.String(), w) {
			t.Errorf("todo_get has no %q: %s", w, out.String())
		}
	}
}

func TestPriorities(t *testing.T) {
	for in, want := range map[string]int{"P1": 1, "p3": 3, "5": 5, "": 0, "none": 0} {
		if got, err := ParsePriority(in); err != nil || got != want {
			t.Errorf("%q: %d %v", in, got, err)
		}
	}
	if _, err := ParsePriority("P7"); err == nil {
		t.Error("P7 is a priority")
	}
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	os.MkdirAll(filepath.Join(dir, "config", "claude-terminus"), 0o700)
	target := filepath.Join(dir, "notes-claude.md")
	os.WriteFile(filepath.Join(dir, "config", "claude-terminus", "todo.json"), []byte(`{"target":"`+target+`"}`), 0o600)
	os.WriteFile(target, []byte("- Shop\n  - Fix totals\n"), 0o644)
	c := NewCompiler(LoadConfig())
	c.Changed, c.Post, c.After = func() {}, func(f func()) { f() }, func(time.Duration, func()) {}
	task := Parse(c.Text())[0].Children[0]
	t.Setenv(EnvList, target)
	t.Setenv(EnvSession, "")
	var out strings.Builder
	MCP(strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"todo_update","arguments":{"id":"`+task.ID+`","priority":"P2"}}}`+"\n"+
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"todo_list","arguments":{}}}`+"\n"), &out, dir)
	if c.Priorities()[task.ID] != 2 || !strings.Contains(out.String(), `Fix totals [P2] ^`+task.ID) {
		t.Errorf("%v %s", c.Priorities(), out.String())
	}
	c.SetPriority(task.ID, 0)
	if _, ok := c.Priorities()[task.ID]; ok {
		t.Error("not taken away")
	}
}
