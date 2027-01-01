package vault

import (
	"context"
	"sync"
	"time"
)

// Lent is an aws-vault that runs on another computer, for sessions here: only what it gives comes
// over, and it asks its user there.
type Lent struct {
	ID     string   `json:"id"`
	Env    []string `json:"env,omitempty"` // for the sessions, besides the address to ask
	Status Status   `json:"status,omitzero"`
}

// Lend is what the aws-vault of a command here is for another computer. ok: it is such a command.
func (s *Server) Lend(command string) (l Lent, ok bool) {
	v := s.Vault(command)
	if v == nil {
		return l, false
	}
	return Lent{ID: ID(command), Env: v.cmd.tabEnv(), Status: v.Status()}, true
}

type lent struct {
	Lent
	ask  func(ctx context.Context, id string) (*Credentials, error)
	kept *kept
}

// kept outlives a lent, which is another one after each change of its status: also while a request
// waits.
type kept struct {
	mu    sync.Mutex
	creds *Credentials
}

// Borrow has sessions here use those of another computer: these, and no others from before. ask gets
// credentials from there.
func (s *Server) Borrow(all []Lent, ask func(ctx context.Context, id string) (*Credentials, error)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := map[string]*lent{}
	for _, l := range all {
		n := &lent{Lent: l, ask: ask, kept: &kept{}}
		if old := s.lent["/"+l.ID]; old != nil {
			n.kept = old.kept
		}
		now["/"+l.ID] = n
	}
	s.lent = now
}

// LentEnv is Env for one of another computer.
func (s *Server) LentEnv(id string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l := s.lent["/"+id]; l != nil {
		return s.env(l.Env, "/"+id)
	}
	return nil
}

func (l *lent) has() *Credentials {
	l.kept.mu.Lock()
	defer l.kept.mu.Unlock()
	return l.kept.creds
}

// get keeps the credentials while they last: the other computer can be off for a while.
func (l *lent) get(ctx context.Context) (*Credentials, error) {
	l.kept.mu.Lock()
	now := l.kept.creds
	l.kept.mu.Unlock()
	if now.left() > spare {
		return now, nil
	}
	if now.left() > 0 { // enough for this request, so it needn't wait for long
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
	}
	c, err := l.ask(ctx, l.ID)
	if err != nil {
		if now.left() > 0 {
			return now, nil
		}
		return nil, err
	}
	l.kept.mu.Lock()
	l.kept.creds = c
	l.kept.mu.Unlock()
	return c, nil
}
