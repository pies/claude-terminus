package server

import (
	"strconv"

	"terminus/internal/claude"
)

// Screen shows a session of a server: a claude.View, and what the app shows itself when claude
// is its own.
type Screen interface {
	claude.View
	Prompted(p *Prompt)
	Said(id string, t *Text) // again with more, as AssistantText
	Shelled(n int, s *Shell) // again as it goes on
	Loaded()                 // all that there was before is there
	Earlier(past int64)      // there is more before that: the call "history" gives it
}

// Mirror keeps a claude.Session, and what shows it, as the server's.
type Mirror struct {
	S          *claude.Session
	Screen     Screen
	State      State // the last one
	epoch, seq int64
	tools      map[int]*claude.Activity
	requests   map[int]*claude.Permission
	rows       int
}

// Has is what to say to the server when watching: it sends the rest.
func (m *Mirror) Has() (epoch, seq int64) { return m.epoch, m.seq }

type elsewhere struct{}

func (elsewhere) Send(any) {} // claude gets its messages from the server

// Apply takes an update in.
func (m *Mirror) Apply(u *Update) {
	first := m.epoch == 0
	if u.Epoch != m.epoch {
		if !first {
			m.S.Pending = nil
			m.Screen.Reset()
		}
		m.epoch, m.rows = u.Epoch, 0
		m.tools, m.requests = map[int]*claude.Activity{}, map[int]*claude.Permission{}
	}
	m.seq = u.Seq
	ended := 0
	if u.State != nil {
		if !first {
			ended = u.State.Ended - m.State.Ended
		}
		m.take(u.State)
	}
	if u.Choices != nil {
		m.S.Commands, m.S.Models = u.Choices.Commands, u.Choices.Models
	}
	fresh := m.rows == 0
	for _, r := range u.Rows {
		m.row(r)
	}
	if fresh && m.rows > 0 {
		m.Screen.Loaded()
	}
	m.Screen.Changed()
	switch {
	case ended <= 0 || m.S.Busy:
	case m.S.Error != "":
		m.Screen.Failed()
	default:
		m.Screen.Finished()
	}
}

func (m *Mirror) take(t *State) {
	m.State = *t
	s := m.S
	s.Out = nil
	if t.State != "" {
		s.Out = elsewhere{}
	}
	s.ID, s.Cwd, s.Title, s.Color, s.Busy, s.Interrupted = t.ID, t.Cwd, t.Title, t.Color, t.Busy, t.Interrupted
	s.Compacting, s.Retry, s.Error, s.Mode, s.Model = t.Compacting, t.Retry, t.Error, t.Mode, t.Model
	s.NoThinking, s.ContextUsed, s.ContextSize = t.NoThinking, t.Context, t.ContextSize
	s.Background, s.Agents, s.Todos = t.Background, t.Agents, t.Todos
	s.Copied(t.Tokens, t.Waits)
}

func (m *Mirror) row(r *Row) {
	known := r.N < m.rows
	m.rows = max(m.rows, r.N+1)
	switch {
	case r.Prompt != nil && !known:
		m.Screen.Prompted(r.Prompt)
	case r.Text != nil:
		m.Screen.Said("row-"+strconv.Itoa(r.N), r.Text)
	case r.Shell != nil:
		m.Screen.Shelled(r.N, r.Shell)
	case r.Note != nil && r.Note.Past > 0:
		if !known {
			m.Screen.Earlier(r.Note.Past)
		}
	case r.Note != nil && !known:
		m.Screen.Note(r.Note.Text, r.Note.Error)
	case r.Tool != nil:
		if a := m.tools[r.N]; a != nil {
			*a = *r.Tool // what shows it has this one
			m.Screen.ToolDone(a)
			return
		}
		m.tools[r.N] = r.Tool
		m.Screen.ToolCall(r.Tool)
	case r.Request != nil:
		m.request(r.N, r.Request)
	}
}

func (m *Mirror) request(n int, q *Request) {
	p := m.requests[n]
	if p == nil {
		if !q.Open { // it was settled before we looked
			return
		}
		p = &claude.Permission{ID: q.ID, Open: true, Req: &claude.Request{Subtype: "can_use_tool", ToolName: q.Tool,
			DisplayName: q.Name, Description: q.About, Input: q.Input, Suggestions: q.Suggestions}}
		m.requests[n] = p
		m.S.Pending = append(m.S.Pending, p)
		m.Screen.Ask(p)
		return
	}
	if !q.Open && p.Open {
		p.Open, p.Verdict = false, q.Verdict
		var left []*claude.Permission
		for _, o := range m.S.Pending {
			if o != p {
				left = append(left, o)
			}
		}
		m.S.Pending = left
		m.Screen.Settled(p)
	}
}
