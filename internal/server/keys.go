package server

import (
	"errors"
	"log/slog"
	"path/filepath"
	"sync"
	"time"

	"claude-terminus/internal/claude"
)

// Keys are the shortcuts that the user changed in the app, by action. The server keeps them, so that
// every client of it has the same: servers that are paired compare theirs, and the last change
// goes to all of them.
type Keys struct {
	Own     map[string][]string `json:"own"` // as GTK writes them: "<Control>t"
	Changed time.Time           `json:"changed"`
}

type keyStore struct {
	mu   sync.Mutex
	file string
}

func newKeyStore() *keyStore {
	return &keyStore{file: filepath.Join(claude.StateHome(), "claude-terminus", "keys.json")}
}

func (s *keyStore) read() Keys {
	var k Keys
	claude.ReadJSON(s.file, &k)
	return k
}

// SavedKeys are the ones kept here.
func SavedKeys() Keys { return newKeyStore().read() }

// ChangeKeys keeps what the user chose just now. It counts as the last change also if another
// computer's clock is ahead.
func ChangeKeys(own map[string][]string) (Keys, error) {
	s := newKeyStore()
	k := Keys{Own: own, Changed: time.Now()}
	if before := s.read().Changed; !k.Changed.After(before) {
		k.Changed = before.Add(time.Millisecond)
	}
	return k, writeJSON(s.file, k)
}

// take keeps those of another computer if they are newer, and says so.
func (s *keyStore) take(k Keys) (bool, error) {
	if len(k.Own) > 200 {
		return false, errors.New("These are too many shortcuts")
	}
	for action, keys := range k.Own {
		if len(action) > 100 || len(keys) > 10 {
			return false, errors.New("These are no shortcuts")
		}
		for _, key := range keys {
			if len(key) > 100 {
				return false, errors.New("These are no shortcuts")
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !k.Changed.After(s.read().Changed) {
		return false, nil
	}
	return true, writeJSON(s.file, k)
}

// compare has this computer and the one at the other end both have the newer ones.
func (s *keyStore) compare(k *Client) {
	mine := s.read()
	r, err := k.Call(Call{Do: "keys", Keys: &mine})
	if err != nil || r.Keys == nil { // it can be of an earlier version
		return
	}
	if _, err := s.take(*r.Keys); err != nil {
		slog.Warn("the shortcuts of another computer were not kept", "error", err)
	}
}

// spreadKeys takes a change to the computers this one is paired with.
func (c *computers) spreadKeys() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, r := range c.all {
		if !r.Work {
			continue
		}
		go func(r Remote) {
			if k, err := r.Connect(func(*Update, *Overview) {}, func() {}); err == nil {
				c.keys.compare(k)
				k.Close()
			}
		}(*r)
	}
}
