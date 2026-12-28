package server

import (
	"cmp"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"claude-terminus/internal/claude"
)

// Updates of Claude Code. Each server looks whether a newer one is out, installs it when a client
// asks, and has its sessions start again to use it. The main server also passes on what the other
// computers say, and the calls to them, so that one button updates all.

// ClaudeCode is what a computer has.
type ClaudeCode struct {
	Computer string `json:"computer,omitempty"` // the name of another one, which said it to this one
	Have     string `json:"have"`
	Out      string `json:"out,omitempty"`      // a newer one
	Old      int    `json:"old,omitempty"`      // sessions that run the one from before an update
	Updating bool   `json:"updating,omitempty"` // now
}

// ClaudeCodes are those of this computer and the ones behind it.
type ClaudeCodes struct {
	All []ClaudeCode `json:"all"`
}

type claudeCode struct {
	// what it does with the real one; tests have their own
	program, version func() string
	latest           func() (string, error)
	update           func() (string, error)

	s         *Server
	mu        sync.Mutex
	here      ClaudeCode
	path, now string // the installed program, and which one it is (claude.ProgramNow)
	looking   bool
	far       map[any]farClaude
	news      map[chan struct{}]bool
}

type farClaude struct {
	k    *Client
	name string
	all  []ClaudeCode
}

func newClaudeCode(s *Server) *claudeCode {
	return &claudeCode{s: s, program: claude.Program, version: claude.Version, update: claude.Update,
		latest: func() (string, error) { return claude.LatestVersion(claude.UpdateChannel()) },
		far:    map[any]farClaude{}, news: map[chan struct{}]bool{}}
}

// changed is called with mu held.
func (u *claudeCode) changed() {
	for w := range u.news {
		select {
		case w <- struct{}{}:
		default:
		}
	}
}

func (u *claudeCode) set(change func()) {
	u.mu.Lock()
	defer u.mu.Unlock()
	was := u.here
	change()
	if u.here != was {
		u.changed()
	}
}

// watch looks for a newer one soon after the start and every 6 hours, and more often whether it was
// updated by something else: Claude Code also does that by itself.
func (u *claudeCode) watch(done <-chan struct{}) {
	ask := time.NewTimer(5 * time.Second)
	defer ask.Stop()
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ask.C:
			ask.Reset(6 * time.Hour)
			u.look()
		case <-tick.C:
			u.mu.Lock()
			path, was := u.path, u.now
			u.mu.Unlock()
			if now := claude.ProgramNow(path); now != "" && now != was {
				u.look()
			}
			u.count()
		case <-done:
			return
		}
	}
}

func (u *claudeCode) look() {
	u.mu.Lock()
	busy := u.looking || u.here.Updating
	u.looking = u.looking || !busy
	u.mu.Unlock()
	if busy {
		return
	}
	path := u.program()
	now, have := claude.ProgramNow(path), u.version()
	latest, err := u.latest()
	if err != nil {
		slog.Debug("no news of Claude Code", "error", err)
	}
	u.set(func() {
		u.looking = false
		if have == "" || u.here.Updating {
			return // there is none, or it is being replaced
		}
		u.path, u.now, u.here.Have = path, now, have
		if err == nil {
			u.here.Out = latest
		} // else offline: what was out still is
		if !claude.Newer(u.here.Out, have) {
			u.here.Out = ""
		}
	})
	u.count()
}

// current is which Claude Code a session starts with now.
func (u *claudeCode) current() string {
	u.mu.Lock()
	path := u.path
	u.mu.Unlock()
	return claude.ProgramNow(path)
}

// outdated is whether the session runs a Claude Code from before an update, and nothing is to
// start it again yet. mu is held.
func (h *Session) outdated(now string) bool {
	if h.run != nil && h.program == "" { // it started before this was known
		h.program = now
	}
	return h.run != nil && !h.stale && now != "" && h.program != now
}

func (s *Server) all() []*Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.sessions)
}

func (u *claudeCode) count() {
	u.mu.Lock()
	now := u.now
	u.mu.Unlock()
	old := 0
	for _, h := range u.s.all() {
		h.mu.Lock()
		if h.outdated(now) {
			old++
		}
		h.mu.Unlock()
	}
	u.set(func() { u.here.Old = old })
}

// install installs the newer one, and has all sessions use it. It says what became of them.
func (u *claudeCode) install() (string, error) {
	busy := false
	u.set(func() {
		busy = u.here.Updating
		u.here.Updating = true
	})
	if busy {
		return "", errors.New("Claude Code is being updated already")
	}
	out, err := u.update()
	have, path := u.version(), u.program()
	fine := false
	u.set(func() {
		u.here.Updating = false
		if fine = err == nil && have != "" && !claude.Newer(u.here.Out, have); fine {
			u.here.Have, u.here.Out = have, ""
			u.path, u.now = path, claude.ProgramNow(path)
		}
	})
	if !fine {
		if out == "" && err != nil {
			out = err.Error()
		}
		slog.Warn("Claude Code was not updated", "error", err, "said", out)
		return "", errors.New(cmp.Or(lastLines(out, 12), "“claude update” installed nothing"))
	}
	slog.Info("Claude Code was updated", "version", have)
	return "Claude Code is now " + have + ". " + u.renew(true), nil
}

// renew starts Claude Code again in the sessions it runs in, so that they go on with the new
// version: at once where that cuts nothing off, else once Claude is done. all is false for only
// those known to run an older one. It says how many.
func (u *claudeCode) renew(all bool) string {
	u.mu.Lock()
	program := u.now
	u.mu.Unlock()
	now, later := 0, 0
	for _, h := range u.s.all() {
		h.mu.Lock()
		switch {
		case h.run == nil || !h.outdated(program) && !all: // it starts with the new one when it is used, or has it
		case h.inUse():
			later++
			h.stale = true
			h.Changed()
		default:
			now++
			h.restart()
		}
		h.mu.Unlock()
	}
	u.count()
	switch {
	case now+later == 0:
		return "Sessions use the new version from their next prompt"
	case later == 0:
		return "Sessions were reloaded to use the new version"
	case now == 0:
		return "Sessions reload to use the new version once Claude is done in them"
	}
	sessions := "sessions"
	if now == 1 {
		sessions = "session"
	}
	return fmt.Sprintf("%d %s reloaded to use the new version, %d more once Claude is done", now, sessions, later)
}

// call does "claude-update" and "claude-renew", here or on the computer that is named.
func (u *claudeCode) call(c *Call) (string, error) {
	if c.Text != "" {
		u.mu.Lock()
		var k *Client
		for _, f := range u.far {
			if f.name == c.Text {
				k = f.k
			}
		}
		u.mu.Unlock()
		if k == nil {
			return "", errors.New(c.Text + " isn't connected")
		}
		r, err := k.Call(Call{Do: c.Do})
		if err != nil {
			return "", err
		}
		return r.Text, nil
	}
	if c.Do == "claude-renew" {
		return u.renew(false), nil
	}
	return u.install()
}

// from takes in what another computer says; nil: its connection is gone.
func (u *claudeCode) from(who any, k *Client, name string, now *ClaudeCodes) {
	u.mu.Lock()
	defer u.mu.Unlock()
	defer u.changed()
	delete(u.far, who)
	if now == nil {
		return
	}
	f := farClaude{k: k, name: name}
	for _, o := range now.All {
		if o.Computer == "" && o.Have != "" {
			o.Computer = name
			f.all = append(f.all, o)
		}
	}
	u.far[who] = f
}

func (u *claudeCode) list() ClaudeCodes {
	u.mu.Lock()
	defer u.mu.Unlock()
	out := ClaudeCodes{All: []ClaudeCode{u.here}}
	for _, f := range u.far {
		out.All = append(out.All, f.all...)
	}
	slices.SortFunc(out.All, func(a, b ClaudeCode) int { return strings.Compare(a.Computer, b.Computer) })
	return out
}

// follow calls f with them, now and when they change, until done is closed or f fails.
func (u *claudeCode) follow(done <-chan struct{}, f func(ClaudeCodes) error) {
	news := make(chan struct{}, 1)
	u.mu.Lock()
	u.news[news] = true
	u.mu.Unlock()
	defer func() {
		u.mu.Lock()
		delete(u.news, news)
		u.mu.Unlock()
	}()
	for f(u.list()) == nil {
		select {
		case <-news:
		case <-done:
			return
		}
	}
}

func (u *claudeCode) updating() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.here.Updating
}

// lastLines is the end of a text: at most n lines.
func lastLines(text string, n int) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
