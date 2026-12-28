package server

import (
	"cmp"
	"crypto/rand"
	"fmt"
	"log/slog"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/todo"
)

// The sessions that check a to-do list's tasks: whether one is done, whether what it waits for
// happened, or what Claude asked leave to look into. They run in the server like any other, and
// close when they are done, unless a client shows them.

const checkModel = "sonnet" // they come often, and need no more

func newSessionID() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// startCheck is called in the list's goroutine.
func (l *list) startCheck(q todo.Question) {
	s, id := l.of.s, newSessionID()
	l.t.StartCheck(q, id)
	cwd, account := cmp.Or(l.t.Folder, claude.Home), l.wish().Account
	go func() {
		fail := func(err error) {
			slog.Warn("a check of a task did not start", "error", err)
			l.post(func() { l.t.SetCheck(id, "failed", err.Error()) })
		}
		_, command := SavedVault(cwd)
		title := []rune(cmp.Or(q.About, q.Label))
		_, err := s.open(&Open{ID: id, forTask: true, Mode: todo.CheckMode, Title: string(title[:min(len(title), 60)]),
			Setup: Setup{Cwd: cwd, Account: account, Model: checkModel, Allow: q.Allow, Vault: command, MCP: l.mcp(id)}})
		if err != nil {
			fail(err)
			return
		}
		h := s.find(id)
		if h == nil {
			return // stopped already
		}
		news, stop := s.listen()
		defer stop()
		if err := h.do(&Call{Do: "prompt", Prompt: &Prompt{Text: q.Told()}}); err != nil {
			fail(err)
			s.closeSession(h)
			return
		}
		h.mu.Lock()
		h.s.Rename(h.s.Title) // also for when it is opened again
		h.mu.Unlock()
		for {
			state, result, asks := h.checkState()
			l.post(func() {
				if k := l.t.Check(id); k != nil {
					k.Asks = asks
				}
				l.t.SetCheck(id, state, result)
			})
			if state == "done" || state == "failed" {
				break
			}
			select {
			case <-news:
			case <-l.over:
				return
			}
		}
		h.mu.Lock()
		shown := len(h.watchers) > 0
		h.mu.Unlock()
		if !shown {
			s.closeSession(h)
		}
	}()
}

// checkState is how far a check's session is.
func (h *Session) checkState() (state, result string, asks bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.s
	switch {
	case h.closed:
		return "failed", "It was stopped before it was done.", false
	case len(s.Pending) > 0:
		if p := s.Pending[0]; p.CanAllow() {
			return "waiting", "Claude asks for permission: " + p.Detail(), true
		}
		return "waiting", s.WaitingText(), false
	case s.Busy || h.starting:
		return "running", "", false
	case h.run == nil:
		return "failed", "Claude stopped before it was done.", false
	case s.Error != "":
		return "failed", s.Error, false
	case s.Interrupted:
		return "failed", "You stopped it.", false
	case len(s.Background)+len(s.Agents) > 0: // it goes on when they are done
		return "running", "", false
	case h.ended == 0: // it has only been asked
		return "running", "", false
	}
	for i := len(h.rows) - 1; i >= 0; i-- {
		if t := h.rows[i].Text; t != nil && t.Text != "" {
			return "done", todo.ShortResult(t.Text), false
		}
	}
	return "failed", "Claude gave no answer.", false
}

func (l *list) allowCheck(id string) {
	h := l.of.s.find(id)
	if h == nil || l.t.Check(id) == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.s.Pending) > 0 && h.s.Pending[0].CanAllow() {
		h.s.Allow(h.s.Pending[0], false)
	}
}

// endCheck stops the session of a check that the user dismissed.
func (l *list) endCheck(id string) {
	h := l.of.s.find(id)
	if h == nil {
		return
	}
	h.mu.Lock()
	shown := len(h.watchers) > 0
	if shown && h.run != nil {
		h.s.Interrupt()
	}
	h.mu.Unlock()
	if !shown {
		go l.of.s.closeSession(h)
	}
}
