package server

import (
	"errors"
	"sync"

	"claude-terminus/internal/running"
)

// runs are the Claude sessions that run on this computer, whatever app they are in: for clients on
// other computers (an app here reads them itself).
type runs struct {
	mu     sync.Mutex
	reader running.Reader
}

func (r *runs) read() []*running.Session {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.reader.Read()
}

// end stops one of them. The number alone could be a later process's.
func (r *runs) end(pid int, id string, force bool) error {
	for _, s := range r.read() {
		if s.Pid == pid && s.ID == id {
			return s.Stop(force)
		}
	}
	return nil // it is gone
}

// notStays: that a session runs on is an answer, not an error.
func notStays(err error) error {
	if errors.Is(err, running.ErrStays) {
		return nil
	}
	return err
}
