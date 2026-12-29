package claude

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

type fakeView struct {
	whole bool // the last text
	log   []string
	texts map[string]string
	cards []*Permission
	tools []*Activity
}

func (v *fakeView) add(f string, a ...any) { v.log = append(v.log, fmt.Sprintf(f, a...)) }
func (v *fakeView) AssistantText(id, text string, whole bool) {
	v.texts[id] = text
	v.whole = whole
}

func (v *fakeView) ToolCall(a *Activity)           { v.tools = append(v.tools, a); v.add("call %s", a.Name) }
func (v *fakeView) ToolDone(a *Activity)           { v.add("done %s %v", a.Name, a.Error) }
func (v *fakeView) Ask(p *Permission)              { v.cards = append(v.cards, p); v.add("ask %s", p.Name()) }
func (v *fakeView) Settled(p *Permission)          { v.add("settled %s", p.Verdict) }
func (v *fakeView) Note(text string, isError bool) { v.add("note %s", text) }
func (v *fakeView) Reset()                         { v.add("reset") }
func (v *fakeView) Changed()                       {}
func (v *fakeView) Finished()                      { v.add("finished") }
func (v *fakeView) Failed()                        { v.add("failed") }

type fakeOut struct{ sent []string }

func (o *fakeOut) Send(v any) {
	b, _ := json.Marshal(v)
	o.sent = append(o.sent, string(b))
}

func start(t *testing.T) (*Session, *fakeView, *fakeOut, func(...string)) {
	v, o := &fakeView{texts: map[string]string{}}, &fakeOut{}
	s := NewSession("one", "/w", v)
	s.Started(o)
	return s, v, o, func(lines ...string) {
		t.Helper()
		for _, l := range lines {
			var m Message
			if err := decode([]byte(l), &m); err != nil {
				t.Fatalf("%v: %s", err, l)
			}
			s.Handle(&m)
		}
	}
}

func TestTurn(t *testing.T) {
	s, v, o, feed := start(t)
	s.Prompt("fix it", nil)
	if !s.Busy || s.State() != "working" || s.Turns != 1 {
		t.Fatal("not working")
	}
	if last := o.sent[len(o.sent)-1]; !strings.Contains(last, "generate_session_title") {
		t.Error("no title asked for:", last)
	}
	feed(`{"type":"control_response","response":{"subtype":"success","request_id":"generate_session_title-1","response":{"title":"Fix it"}}}`,
		`{"type":"system","subtype":"init","cwd":"/w","session_id":"one","model":"claude-opus-5-5","permissionMode":"default"}`,
		`{"type":"stream_event","event":{"type":"message_start","message":{"id":"m1","usage":{"input_tokens":2,"cache_read_input_tokens":100,"cache_creation_input_tokens":50,"output_tokens":1}}}}`,
		`{"type":"stream_event","event":{"type":"content_block_start","content_block":{"type":"text","text":""}}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"On "}}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"it."}}}`,
		`{"type":"assistant","message":{"id":"m1","content":[{"type":"text","text":"On it."}],"usage":{"input_tokens":2,"cache_read_input_tokens":100,"cache_creation_input_tokens":50,"output_tokens":1}}}`,
		`{"type":"assistant","message":{"id":"m1","content":[{"type":"tool_use","id":"t1","name":"Write","input":{"file_path":"/w/a.txt","content":"x\ny"}}]}}`,
		`{"type":"stream_event","event":{"type":"message_delta","usage":{"output_tokens":30}}}`,
		`{"type":"control_request","request_id":"r1","request":{"subtype":"can_use_tool","tool_name":"Write","input":{"file_path":"/w/a.txt","content":"x\ny","n":12345678901234567},"permission_suggestions":[{"type":"setMode","mode":"acceptEdits"}]}}`)
	if !v.whole {
		t.Error("the text is not whole")
	}
	if s.Title != "Fix it" || v.texts["m1"] != "On it." || s.ContextUsed != 152 || s.Tokens() != 182 {
		t.Errorf("title %q, text %q, context %d, tokens %d", s.Title, v.texts["m1"], s.ContextUsed, s.Tokens())
	}
	if s.State() != "waiting" || s.WaitingText() != "Needs your permission to use Write" || v.cards[0].Detail() != "Write: /w/a.txt" {
		t.Error("not waiting:", s.State(), s.WaitingText())
	}
	s.Allow(v.cards[0], true)
	s.Allow(v.cards[0], true) // twice does nothing
	last := o.sent[len(o.sent)-1]
	if !strings.Contains(last, `"n":12345678901234567`) || !strings.Contains(last, `"updatedPermissions":[{"type":"setMode"`) {
		t.Error("answer:", last)
	}
	feed(`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"File created"}]},"tool_use_result":{"type":"create","filePath":"/w/a.txt","content":"x\ny","structuredPatch":[]}}`,
		`{"type":"result","subtype":"success","is_error":false,"result":"On it.","modelUsage":{"claude-opus-5-5":{"contextWindow":500000}}}`)
	a := v.tools[0]
	if len(a.Changes) != 1 || !a.Changes[0].Created || len(a.Changes[0].Hunks[0].Lines) != 2 {
		t.Errorf("changes %+v", a.Changes)
	}
	want := []string{"call Write", "ask Write", "settled Allowed (always)", "done Write false", "finished"}
	if !reflect.DeepEqual(v.log, want) {
		t.Errorf("log %q", v.log)
	}
	if s.State() != "idle" || s.ContextWindow() != 500000 {
		t.Error("state", s.State(), s.ContextWindow())
	}
}

// Claude Code can say of a turn with a whole answer that it was an error.
func TestAnswerIsNoError(t *testing.T) {
	s, v, _, feed := start(t)
	s.Prompt("a", nil)
	feed(`{"type":"stream_event","event":{"type":"message_start","message":{"id":"m","model":"claude-opus-5-5"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"All done."}}}`,
		`{"type":"assistant","message":{"id":"m","model":"claude-opus-5-5","content":[{"type":"text","text":"All done."}]}}`,
		`{"type":"result","subtype":"success","is_error":true,"result":"All done."}`)
	if s.State() != "idle" || s.Error != "" || !reflect.DeepEqual(v.log, []string{"finished"}) {
		t.Errorf("%s %q %q", s.State(), s.Error, v.log)
	}
	s.Prompt("b", nil) // an error in a later turn is one
	feed(`{"type":"result","subtype":"success","is_error":true,"result":"All done."}`)
	if s.State() != "error" {
		t.Error(s.State())
	}
}

func TestInterruptErrorAndClear(t *testing.T) {
	s, v, _, feed := start(t)
	s.Prompt("a", nil)
	feed(`{"type":"result","subtype":"error_during_execution","is_error":true,"terminal_reason":"aborted_tools"}`)
	if s.State() != "idle" || !s.Interrupted {
		t.Error("interrupted:", s.State())
	}
	s.Prompt("b", nil)
	feed(`{"type":"assistant","message":{"id":"x","model":"<synthetic>","content":[{"type":"text","text":"API Error: overloaded"}]}}`,
		`{"type":"result","subtype":"success","is_error":true,"result":"API Error: overloaded"}`)
	if s.State() != "error" || s.Error != "API Error: overloaded" {
		t.Error("error:", s.State(), s.Error)
	}
	s.Title = "Old"
	feed(`{"type":"conversation_reset","new_conversation_id":"z","trigger":"clear"}`,
		`{"type":"system","subtype":"init","session_id":"two","cwd":"/w2"}`)
	if s.ID != "two" || s.Cwd != "/w2" || s.Title != "" || s.Turns != 0 || s.State() == "error" {
		t.Errorf("after clear: %+v", s)
	}
	want := []string{"note Interrupted", "finished", "note Stopped", "failed", "reset"}
	if !reflect.DeepEqual(v.log, want) {
		t.Errorf("log %q", v.log)
	}
}

func TestTasksAndTodos(t *testing.T) {
	s, _, o, feed := start(t)
	s.Prompt("a", nil)
	feed(`{"type":"assistant","message":{"id":"m","content":[{"type":"tool_use","id":"ag","name":"Agent","input":{}},{"type":"tool_use","id":"b","name":"Bash","input":{"command":"make"}},{"type":"tool_use","id":"mo","name":"Monitor","input":{}},{"type":"tool_use","id":"c1","name":"TaskCreate","input":{"subject":"One","activeForm":"Doing one"}}]}}`,
		`{"type":"system","subtype":"task_started","task_id":"A","tool_use_id":"ag","subagent_type":"Explore","is_backgrounded":false,"task_type":"local_agent","description":"look"}`,
		`{"type":"system","subtype":"task_started","task_id":"B","tool_use_id":"b","is_backgrounded":false,"task_type":"local_bash"}`,
		`{"type":"system","subtype":"task_started","task_id":"M","tool_use_id":"mo","is_backgrounded":true,"task_type":"local_bash"}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"c1","content":"ok"}]},"tool_use_result":{"task":{"id":"7","subject":"One"}}}`,
		`{"type":"assistant","parent_tool_use_id":"ag","agent_id":"A","message":{"id":"s","content":[{"type":"tool_use","id":"tw","name":"TodoWrite","input":{"todos":[{"content":"x","status":"completed","activeForm":"X"},{"content":"y","status":"in_progress","activeForm":"Ying"}]}}]}}`,
		`{"type":"user","parent_tool_use_id":"ag","message":{"content":[{"type":"tool_result","tool_use_id":"tw","content":"ok"}]}}`)
	if st := s.StepOf("A"); st == nil || *st != (Step{1, 2, 2, "Ying"}) {
		t.Errorf("agent's step %+v", st)
	}
	if !s.Waits() || len(s.Agents) != 1 || len(s.Todos[""]) != 1 {
		t.Errorf("waits %v agents %v todos %v", s.Waits(), s.Agents, s.Todos)
	}
	s.ToBackground()
	if last := o.sent[len(o.sent)-1]; !strings.Contains(last, `"background_tasks"`) {
		t.Error(last)
	}
	// So does a prompt, also for what starts before Claude has read it.
	count := func() (n int) {
		for _, m := range o.sent {
			n += strings.Count(m, `"background_tasks"`)
		}
		return n
	}
	s.Busy = true
	s.Prompt("wait", nil)
	if count() != 2 {
		t.Error(count(), "after a prompt")
	}
	feed(`{"type":"system","subtype":"task_started","task_id":"L","tool_use_id":"l","is_backgrounded":false,"task_type":"local_bash"}`)
	if count() != 3 {
		t.Error(count(), "for a late command")
	}
	feed(`{"type":"system","subtype":"task_updated","task_id":"L","patch":{"is_backgrounded":true}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"l","content":"ok"}]}}`,
		`{"type":"system","subtype":"task_started","task_id":"L2","tool_use_id":"l2","is_backgrounded":false,"task_type":"local_bash"}`,
		`{"type":"system","subtype":"task_updated","task_id":"L2","patch":{"status":"completed"}}`)
	if count() != 3 {
		t.Error(count(), "after it was read")
	}
	feed(`{"type":"system","subtype":"background_tasks_changed","tasks":[{"task_id":"B","task_type":"local_bash","description":"make"},{"task_id":"M","task_type":"local_bash","description":"watch"},{"task_id":"A","task_type":"local_agent"}]}`,
		`{"type":"system","subtype":"task_updated","task_id":"B","patch":{"is_backgrounded":true}}`,
		`{"type":"system","subtype":"task_updated","task_id":"A","patch":{"is_backgrounded":true}}`)
	if s.Waits() || s.BackgroundText() != "1 agent, 1 monitor, 1 shell" || !s.Agents[0].Background {
		t.Error(s.Waits(), s.BackgroundText())
	}
	feed(`{"type":"system","subtype":"task_notification","task_id":"A","status":"completed"}`,
		`{"type":"assistant","message":{"id":"n","content":[{"type":"tool_use","id":"u1","name":"TaskUpdate","input":{"taskId":"7","status":"in_progress"}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"u1","content":"ok"}]}}`)
	if st := s.StepOf(""); len(s.Agents) != 0 || *st != (Step{0, 1, 1, "Doing one"}) {
		t.Errorf("agents %v step %+v", s.Agents, st)
	}
}

func TestHistoryAndChanges(t *testing.T) {
	ProjectsDir = t.TempDir()
	path := filepath.Join(ProjectsDir, "-w", "sid.jsonl")
	os.MkdirAll(filepath.Dir(path), 0o755)
	rows := []string{
		`{"type":"user","cwd":"/w","timestamp":"2026-01-02T10:00:00Z","message":{"role":"user","content":"hello"}}`,
		`{"type":"user","isMeta":true,"message":{"role":"user","content":"hidden"}}`,
		`{"type":"assistant","timestamp":"2026-01-02T10:00:01Z","message":{"id":"m1","model":"claude-opus-5-5","content":[{"type":"text","text":"one"}],"usage":{"input_tokens":5,"output_tokens":2}}}`,
		`{"type":"assistant","timestamp":"2026-01-02T10:00:01Z","message":{"id":"m1","model":"claude-opus-5-5","content":[{"type":"text","text":"two"}],"usage":{"input_tokens":5,"output_tokens":2}}}`,
		`{"type":"assistant","timestamp":"2026-01-02T10:00:02Z","message":{"id":"m2","model":"claude-opus-5-5","content":[{"type":"tool_use","id":"e","name":"Edit","input":{"file_path":"/w/a"}}],"usage":{"input_tokens":9,"output_tokens":1}}}`,
		`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"e","content":"ok"}]},"toolUseResult":{"filePath":"/w/a","structuredPatch":[{"oldStart":1,"oldLines":1,"newStart":1,"newLines":2,"lines":["-a","+b","+c"]}]}}`,
		`{"type":"user","message":{"role":"user","content":"<command-name>/compact</command-name><command-args> now </command-args>"}}`,
		`{"type":"user","message":{"role":"user","content":"<bash-input>ls</bash-input>"}}`,
		`{"type":"user","message":{"role":"user","content":"<bash-stdout>a\n</bash-stdout><bash-stderr></bash-stderr>"}}`,
		`{"type":"ai-title","aiTitle":"Greeting"}`,
	}
	os.WriteFile(path, []byte(strings.Join(rows, "\n")+"\n"), 0o600)
	h := ReadHistory("sid", "")
	if len(h.Items) != 5 || h.Items[0].User.Text != "hello" || h.Items[1].Text != "one\n\ntwo" || !h.Items[2].Tool.Done ||
		h.Items[3].User.Text != "/compact now" || *h.Items[4].Shell != (ShellItem{"ls", "a", ""}) {
		t.Errorf("items %+v", h.Items)
	}
	if h.Title != "Greeting" || h.Used != 9 || h.Tokens != 17 {
		t.Errorf("%+v", h)
	}
	if h.Interrupted {
		t.Error("interrupted")
	}
	stopped := `{"type":"user","message":{"role":"user","content":[{"type":"text","text":"[Request interrupted by user]"}]}}`
	os.WriteFile(filepath.Join(ProjectsDir, "-w", "stopped.jsonl"), []byte(strings.Join(append(slices.Clone(rows), stopped), "\n")+"\n"), 0o600)
	os.WriteFile(filepath.Join(ProjectsDir, "-w", "went-on.jsonl"), []byte(strings.Join(append(slices.Clone(rows), stopped, rows[0]), "\n")+"\n"), 0o600)
	if h := ReadHistory("stopped", ""); !h.Interrupted || len(h.Items) != 5 {
		t.Errorf("stopped: %+v", h)
	}
	if ReadHistory("went-on", "").Interrupted {
		t.Error("it went on")
	}
	c := NewChanges(path)
	if !c.Read() || c.Read() {
		t.Error("read")
	}
	if f := c.Files["/w/a"]; f == nil || f.Added != 2 || f.Removed != 1 || f.Edits[0].Tool != "Edit" {
		t.Errorf("%+v", f)
	}
}

func TestForkArgs(t *testing.T) {
	o := Options{SessionID: "new", Fork: "old", At: "msg", Effort: "high", Dirs: []string{"/a b"}}
	if got := strings.Join(o.args(), " "); !strings.Contains(got, "--session-id new --resume old --fork-session --resume-session-at msg --effort high --add-dir=/a b") {
		t.Error(got)
	}
	o.Resume = true // it has a transcript of its own now
	if got := strings.Join(o.args(), " "); !strings.Contains(got, "--resume new") || strings.Contains(got, "fork") {
		t.Error(got)
	}
}

func TestPoints(t *testing.T) {
	ProjectsDir = t.TempDir()
	path := filepath.Join(ProjectsDir, "-w", "sid.jsonl")
	os.MkdirAll(filepath.Dir(path), 0o755)
	os.WriteFile(path, []byte(strings.Join([]string{
		`{"type":"user","uuid":"u0","message":{"role":"user","content":"too old"}}`,
		`{"type":"user","uuid":"c","isCompactSummary":true,"message":{"role":"user","content":"summary"}}`,
		`{"type":"user","uuid":"u1","message":{"role":"user","content":"hello"}}`,
		`{"type":"assistant","uuid":"a1","message":{"id":"m1","role":"assistant","content":[{"type":"text","text":"hi"}]}}`,
		`{"type":"user","uuid":"r","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"x","content":"out"}]}}`,
		`{"type":"assistant","uuid":"a2","message":{"id":"m2","role":"assistant","content":[{"type":"text","text":"done"}]}}`,
		`{"type":"user","uuid":"u2","message":{"role":"user","content":"more"}}`,
		`{"type":"assistant","uuid":"a3","message":{"id":"m3","role":"assistant","content":[{"type":"text","text":"later"}]}}`,
		`{"type":"agent-color","agentColor":"red","sessionId":"sid"}`,
	}, "\n")+"\n"), 0o644)
	p := Points("sid")
	if len(p) != 2 || p[0].ID != "u1" || p[0].Before != "" || p[1].ID != "u2" || p[1].Before != "a2" || p[1].Text != "more" {
		t.Errorf("%+v", p)
	}
	h := ReadHistory("sid", "a2")
	if n := len(h.Items); n == 0 || h.Items[n-1].Text != "done" || h.Color != "red" {
		t.Errorf("%+v", h)
	}
	if h := ReadHistory("sid", "nowhere"); len(h.Items) != 0 || !h.Cut {
		t.Errorf("%+v", h)
	}
}

func TestQuery(t *testing.T) {
	s, v, o, feed := start(t)
	got := ""
	s.Query("get_status", nil, func(d json.RawMessage, err error) { got += string(d) + fmt.Sprint(err) })
	if !strings.Contains(o.sent[len(o.sent)-1], `"request_id":"get_status-1"`) {
		t.Fatal(o.sent)
	}
	feed(`{"type":"control_response","response":{"subtype":"success","request_id":"get_status-1","response":{"a":1}}}`)
	s.Query("get_plan", nil, func(_ json.RawMessage, err error) { got += " " + err.Error() })
	feed(`{"type":"control_response","response":{"subtype":"error","request_id":"get_plan-2","error":"no"}}`)
	s.Query("get_plan", nil, func(_ json.RawMessage, err error) { got += " " + err.Error() })
	s.Stopped()
	if got != `{"a":1}<nil> no The session is not running` || len(v.log) != 0 {
		t.Error(got, v.log)
	}
}

func TestStoppedText(t *testing.T) {
	s, v, _, feed := start(t)
	s.Prompt("go", nil)
	feed(`{"type":"stream_event","event":{"type":"message_start","message":{"id":"m1"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"Half a"}}}`)
	if v.whole {
		t.Error("there may be more")
	}
	feed(`{"type":"result","subtype":"error_during_execution","terminal_reason":"aborted_streaming"}`)
	if !v.whole || v.texts["m1"] != "Half a" {
		t.Errorf("%v %q", v.whole, v.texts["m1"])
	}
}

func TestModelSwitchAndThinking(t *testing.T) {
	s, _, o, feed := start(t)
	no, yes := false, true
	s.Models = []ModelInfo{{Value: "haiku", ResolvedModel: "claude-haiku-5-5", ThinkingOff: &no},
		{Value: "old", ResolvedModel: "claude-haiku-4-5", ThinkingOff: &yes}}
	s.Model = "claude-haiku-5-5"
	if !s.AlwaysThinks() {
		t.Error("haiku 5.5 can't stop thinking")
	}
	s.SetModel(s.Models[1])
	// Before the next turn, the context usage still names the old model.
	feed(`{"type":"control_response","response":{"subtype":"success","request_id":"get_context_usage-2","response":{"rawMaxTokens":200000,"model":"claude-haiku-5-5"}}}`)
	if s.Model != "claude-haiku-4-5" || s.AlwaysThinks() {
		t.Fatal(s.Model)
	}
	s.SetThinking(false)
	if last := o.sent[len(o.sent)-1]; !s.NoThinking || !strings.Contains(last, `"max_thinking_tokens":0`) {
		t.Error(last)
	}
	s.SetThinking(true)
	if last := o.sent[len(o.sent)-1]; s.NoThinking || !strings.Contains(last, `"max_thinking_tokens":null`) {
		t.Error(last)
	}
}

// Page by page, all of a long conversation comes, once and in order.
func TestReadEarlier(t *testing.T) {
	ProjectsDir = t.TempDir()
	path := filepath.Join(ProjectsDir, "-w", "long.jsonl")
	os.MkdirAll(filepath.Dir(path), 0o755)
	var rows []string
	var want []string
	rows = append(rows, `{"type":"summary","summary":"x"}`)
	for i := range 900 {
		if i == 200 { // a big one: no page has room for it
			rows = append(rows, `{"type":"user","message":{"role":"user","content":"big `+strings.Repeat("x", 3<<20)+`"}}`)
			want = append(want, "big")
		}
		rows = append(rows,
			fmt.Sprintf(`{"type":"user","message":{"role":"user","content":"p%d"}}`, i),
			fmt.Sprintf(`{"type":"assistant","message":{"id":"m%d","content":[{"type":"tool_use","id":"t%d","name":"mcp__a__b","input":{}}]}}`, i, i),
			fmt.Sprintf(`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t%d","content":"r%d"}]}}`, i, i))
		want = append(want, fmt.Sprintf("p%d", i), fmt.Sprintf("mcp__a__b r%d", i))
	}
	os.WriteFile(path, []byte(strings.Join(rows, "\n")+"\n"), 0o600)
	said := func(h *History) (out []string) {
		for _, it := range h.Items {
			switch {
			case it.User != nil:
				out = append(out, firstLine(strings.Fields(it.User.Text)[0]))
			case it.Tool != nil:
				if !it.Tool.Done {
					t.Error("a tool still runs")
				}
				out = append(out, it.Tool.Name+" "+it.Tool.Text)
			}
		}
		return out
	}
	h := ReadHistory("long", "")
	got, pages := said(h), 0
	for h.Past > 0 && pages < 100 {
		h = ReadEarlier("long", h.Past)
		got = append(said(h), got...)
		pages++
	}
	if !slices.Equal(got, want) {
		t.Errorf("%d of %d in %d pages, from %q", len(got), len(want), pages, got[:min(len(got), 5)])
	}
	if pages < 5 || pages > 40 {
		t.Errorf("%d pages", pages)
	}
	if h := ReadEarlier("gone", 100); len(h.Items) != 0 || h.Past != 0 {
		t.Errorf("%+v", h)
	}
}
