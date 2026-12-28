package server

import (
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/project"
)

// The projects and their tabs, which the server keeps for all its clients. A client that changes one
// says which state of it that is based on (Seq). If another client was first, it gets ErrChanged: it
// puts the two together (project.Merge) once the news of that is there, and tries again.

// Workspace is all of them, or what of it is new to a client.
type Workspace struct {
	Epoch    string           `json:"epoch"` // another one: they were lost, and what a client has counts
	Seq      int64            `json:"seq"`
	Defaults project.Defaults `json:"defaults"`
	Kept     bool             `json:"kept,omitempty"` // Defaults were set by a client
	Spaces   []project.Space  `json:"spaces,omitempty"`
	IDs      []string         `json:"ids,omitempty"` // of all there are
}

// ErrChanged: another client changed it first.
var ErrChanged = errors.New("Another app has changed this project meanwhile")

// IsChanged is whether that is the answer of a server.
func IsChanged(err error) bool { return err != nil && err.Error() == ErrChanged.Error() }

const (
	spacesMost = 2000 // more is no use of an app of ours
	tabsMost   = 1000
)

type spaces struct {
	mu   sync.Mutex
	file string
	all  Workspace
	news map[chan struct{}]bool
}

func newSpaces() *spaces {
	p := &spaces{file: filepath.Join(claude.StateHome(), "claude-terminus", "spaces.json"), news: map[chan struct{}]bool{}}
	if !claude.ReadJSON(p.file, &p.all) || p.all.Epoch == "" {
		p.all = Workspace{Epoch: newSessionID()}
	}
	return p
}

// save is called with mu held. What could not be saved is not changed.
func (p *spaces) save(now Workspace) error {
	now.Seq = p.all.Seq + 1
	if err := writeJSON(p.file, now); err != nil {
		return err
	}
	p.all = now
	for w := range p.news {
		select {
		case w <- struct{}{}:
		default:
		}
	}
	return nil
}

func (p *spaces) index(id string) int {
	return slices.IndexFunc(p.all.Spaces, func(s project.Space) bool { return s.ID == id })
}

// put keeps a space as a client has it. part: from another device.
func (p *spaces) put(s *project.Space, part bool) (*Workspace, error) {
	if s == nil || s.ID == "" || len(s.ID) > 100 || len(s.Tabs) > tabsMost {
		return nil, errors.New("Not a project")
	}
	keys := map[string]bool{}
	for _, t := range s.Tabs {
		if t.Key == "" || keys[t.Key] {
			return nil, errors.New("A tab has no name of its own")
		}
		keys[t.Key] = true
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	i := p.index(s.ID)
	var was *project.Space
	if i >= 0 {
		was = &p.all.Spaces[i]
	}
	if was != nil && was.Seq != s.Seq || was == nil && s.Seq != 0 {
		return nil, ErrChanged
	}
	if was == nil && len(p.all.Spaces) >= spacesMost {
		return nil, errors.New("There are too many projects")
	}
	kept := *s
	if part {
		if err := partSpace(&kept, was); err != nil {
			return nil, err
		}
	}
	if pr := kept.Project; part && pr != nil && slices.ContainsFunc(p.all.Spaces, func(o project.Space) bool {
		return o.ID != s.ID && o.Project != nil && o.Project.Name == pr.Name
	}) { // (the app sees to that itself)
		return nil, fmt.Errorf("Another project is called %q", pr.Name)
	}
	if was != nil && was.Same(kept) {
		return &Workspace{Epoch: p.all.Epoch, Seq: p.all.Seq, Defaults: p.all.Defaults, Kept: p.all.Kept, Spaces: []project.Space{*was}}, nil
	}
	now := p.all
	now.Spaces = slices.Clone(now.Spaces)
	kept.Seq = now.Seq + 1
	if i >= 0 {
		now.Spaces[i] = kept
	} else {
		now.Spaces = append(now.Spaces, kept)
	}
	if err := p.save(now); err != nil {
		return nil, err
	}
	return &Workspace{Epoch: now.Epoch, Seq: p.all.Seq, Defaults: now.Defaults, Kept: now.Kept, Spaces: []project.Space{kept}}, nil
}

// partSpace keeps another device to what is its business: programs that run here, files that are
// read, and what shows on this computer's screen stay as they are.
func partSpace(s, was *project.Space) error {
	if was == nil {
		if s.Project == nil {
			return errors.New("A new project needs a name")
		}
		s.Closed = max(1, time.Now().Unix())
		was = &project.Space{Project: &project.Project{}}
	} else {
		s.Closed = was.Closed
	}
	if (s.Project == nil) != (was.Project == nil) {
		return errors.New("Only an app on the computer itself can do this")
	}
	if s.Project != nil {
		p := *s.Project
		p.Todo, p.Vault, p.VaultCommand, p.Browser = was.Project.Todo, was.Project.Vault, was.Project.VaultCommand, was.Project.Browser
		if p.Name == "" {
			return errors.New("A project needs a name")
		}
		if f := p.Folder; f != was.Project.Folder && f != "" && (!filepath.IsAbs(f) || !claude.IsDir(f)) {
			return fmt.Errorf("There is no folder %s", f)
		}
		if a := p.Account; a != was.Project.Account && a != "" && !slices.Contains(claude.Accounts(), a) {
			return fmt.Errorf("There is no account %q", a)
		}
		s.Project = &p
	}
	s.Tabs = slices.Clone(s.Tabs)
	for i := range s.Tabs {
		t := &s.Tabs[i]
		var old project.Tab
		if j := slices.IndexFunc(was.Tabs, func(o project.Tab) bool { return o.Key == t.Key }); j >= 0 {
			old = was.Tabs[j]
		}
		t.File, t.Pictures = old.File, old.Pictures
		if t.ID != "" && !sessionID.MatchString(t.ID) || t.Fork != "" && !sessionID.MatchString(t.Fork) {
			return errors.New("Not a session's ID")
		}
	}
	return nil
}

func (p *spaces) drop(id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	i := p.index(id)
	if i < 0 {
		return nil
	}
	now := p.all
	now.Spaces = slices.Delete(slices.Clone(now.Spaces), i, i+1)
	return p.save(now)
}

func (p *spaces) set(d *project.Defaults) error {
	if d == nil {
		return errors.New("Nothing was set")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.all.Defaults == *d && p.all.Kept {
		return nil
	}
	now := p.all
	now.Defaults, now.Kept = *d, true
	return p.save(now)
}

// since is what changed after seq.
func (p *spaces) since(seq int64) *Workspace {
	p.mu.Lock()
	defer p.mu.Unlock()
	w := p.all
	w.Spaces = nil
	for _, s := range p.all.Spaces {
		w.IDs = append(w.IDs, s.ID)
		if s.Seq > seq {
			w.Spaces = append(w.Spaces, s)
		}
	}
	return &w
}

// follow calls f with all of them, and then with what changes, until done is closed or f fails.
func (p *spaces) follow(done <-chan struct{}, f func(*Workspace) error) {
	news := make(chan struct{}, 1)
	p.mu.Lock()
	p.news[news] = true
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.news, news)
		p.mu.Unlock()
	}()
	seq := int64(-1)
	for {
		w := p.since(seq)
		if w.Seq != seq {
			if f(w) != nil {
				return
			}
			seq = w.Seq
		}
		select {
		case <-news:
		case <-done:
			return
		}
	}
}

// renamed: a session goes on with another ID, after /clear. Its tab does, also with no client there.
func (p *spaces) renamed(old, id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now, found := p.all, false
	now.Spaces = slices.Clone(now.Spaces)
	for i := range now.Spaces {
		s := &now.Spaces[i]
		if j := slices.IndexFunc(s.Tabs, func(t project.Tab) bool { return t.ID == old && t.Computer == "" }); j >= 0 {
			s.Tabs = slices.Clone(s.Tabs)
			s.Tabs[j].ID, s.Tabs[j].Fork, s.Tabs[j].At = id, "", ""
			s.Seq, found = now.Seq+1, true
		}
	}
	if !found {
		return
	}
	if err := p.save(now); err != nil {
		slog.Warn("a tab's new conversation was not saved", "error", err)
	}
}

// projects are those open in the app, and the closed ones; false: no client has said yet which there are.
func (p *spaces) projects() (open, closed []*project.Project, known bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, s := range p.all.Spaces {
		switch {
		case s.Project == nil:
		case s.Closed == 0:
			open = append(open, s.Project)
		default:
			closed = append(closed, s.Project)
		}
	}
	return open, closed, p.all.Seq > 0
}

// spaceCall does a client's call.
func (k *conn) spaceCall(c *Call, r *Reply) (err error) {
	p := k.s.spaces
	switch c.Do {
	case "space-put":
		r.Spaces, err = p.put(c.Space, k.device)
	case "space-drop":
		err = p.drop(c.Text)
	case "space-defaults":
		err = p.set(c.Defaults)
	}
	return err
}
