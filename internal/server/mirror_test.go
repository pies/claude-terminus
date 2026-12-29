package server

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"terminus/internal/claude"
)

// screen keeps what a Mirror shows, as a window would.
type screen struct {
	got   []string
	tools []*claude.Activity
}

func (s *screen) add(f string, a ...any)                 { s.got = append(s.got, fmt.Sprintf(f, a...)) }
func (s *screen) AssistantText(id, t string, whole bool) {}
func (s *screen) Said(id string, t *Text)                { s.add("%s %s %v", id, t.Text, t.Whole) }
func (s *screen) ToolCall(a *claude.Activity)            { s.tools = append(s.tools, a); s.add("call %s", a.ID) }
func (s *screen) ToolDone(a *claude.Activity)            { s.add("done %s %v", a.Text, a == s.tools[0]) }
func (s *screen) Ask(p *claude.Permission)               { s.add("ask %s", p.ID) }
func (s *screen) Settled(p *claude.Permission)           { s.add("settled %s", p.Verdict) }
func (s *screen) Note(t string, _ bool)                  { s.add("note %s", t) }
func (s *screen) Reset()                                 { s.add("reset") }
func (s *screen) Changed()                               {}
func (s *screen) Finished()                              { s.add("finished") }
func (s *screen) Failed()                                { s.add("failed") }
func (s *screen) Prompted(p *Prompt)                     { s.add("prompt %s", p.Text) }
func (s *screen) Shelled(n int, c *Shell)                { s.add("shell %s %v", c.Out, c.Running) }
func (s *screen) Earlier(past int64)                     { s.add("earlier %d", past) }
func (s *screen) Loaded()                                { s.add("loaded") }

func TestMirror(t *testing.T) {
	sc := &screen{}
	s := claude.NewSession(id, "/", sc)
	m := &Mirror{S: s, Screen: sc}
	step := func(u Update, want ...string) {
		t.Helper()
		sc.got = nil
		m.Apply(&u)
		if !slices.Equal(sc.got, want) {
			t.Errorf("got\n%s\nwant\n%s", strings.Join(sc.got, "\n"), strings.Join(want, "\n"))
		}
	}
	ask := func(open bool, verdict string) *Row {
		return &Row{N: 2, Request: &Request{ID: "p1", Tool: "Bash", Open: open, Verdict: verdict}}
	}
	// What ended before we came is no news; what was answered isn't asked.
	step(Update{Epoch: 5, Seq: 9, State: &State{ID: id, Cwd: "/", State: "idle", Ended: 3, Tokens: 7}, Rows: []*Row{
		{N: 0, Prompt: &Prompt{Text: "Hi"}}, {N: 1, Tool: &claude.Activity{ID: "t1", Name: "Bash"}}, ask(false, "Allowed")}},
		"prompt Hi", "call t1", "loaded")
	if e, q := m.Has(); e != 5 || q != 9 || s.Out == nil || s.State() != "idle" || s.Tokens() != 7 {
		t.Errorf("has %d %d, state %q, %d tokens", e, q, s.State(), s.Tokens())
	}
	step(Update{Epoch: 5, Seq: 12, State: &State{State: "waiting", Busy: true, Ended: 3, Waits: true}, Rows: []*Row{
		{N: 1, Tool: &claude.Activity{ID: "t1", Name: "Bash", Done: true, Text: "files"}},
		{N: 3, Request: &Request{ID: "p2", Tool: "Edit", Open: true}}}},
		"done files true", "ask p2")
	if s.State() != "waiting" || len(s.Pending) != 1 || !s.Waits() {
		t.Errorf("state %q, %d pending", s.State(), len(s.Pending))
	}
	step(Update{Epoch: 5, Seq: 14, State: &State{State: "idle", Ended: 4}, Rows: []*Row{
		{N: 3, Request: &Request{ID: "p2", Tool: "Edit", Verdict: "Denied"}}, {N: 4, Text: &Text{Text: "Done", Whole: true}}}},
		"settled Denied", "row-4 Done true", "finished")
	if len(s.Pending) != 0 || s.Waits() {
		t.Error("it still waits")
	}
	step(Update{Epoch: 5, Seq: 15, State: &State{State: "error", Error: "no", Ended: 5}}, "failed")
	step(Update{Epoch: 6, Seq: 20, State: &State{Ended: 5}, Rows: []*Row{{N: 0, Prompt: &Prompt{Text: "New"}}}}, "reset", "prompt New", "loaded")
	if s.Out != nil {
		t.Error("claude does not run")
	}
}
