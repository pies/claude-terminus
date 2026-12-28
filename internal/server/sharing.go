package server

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/shared"
)

// The skills, CLAUDE.md, hooks and settings of Claude Code are the same on all computers, for those
// that the user turned it on for. The main server compares its own with those of each computer, over
// the connection it holds: what changed on one since they were the same goes to the other, and from
// there to the rest. What changed on both is the user's to choose.

// Sharing is how it is with one computer.
type Sharing struct {
	ID      string          `json:"id"`
	Name    string          `json:"name"`
	On      bool            `json:"on,omitempty"`
	There   bool            `json:"there,omitempty"`   // it is connected
	Differ  []shared.Change `json:"differ,omitempty"`  // the user has to choose
	Problem string          `json:"problem,omitempty"` // of the last time
	Doing   string          `json:"doing,omitempty"`   // the item that goes over now
	Same    time.Time       `json:"same,omitzero"`     // when all was the same last, but for these
}

// ShareCall is what the app here wants.
type ShareCall struct {
	ID   string          `json:"id"`
	Do   string          `json:"do"` // preview, on, off, here (keep what is here), there, show, own, take (All)
	Name string          `json:"name,omitempty"`
	All  []shared.Change `json:"all,omitempty"`
}

// SharePreview is what turning it on would change, or an item as it is here and there.
type SharePreview struct {
	Changes []shared.Change `json:"changes,omitempty"`
	Here    *shared.Content `json:"here,omitempty"`
	There   *shared.Content `json:"there,omitempty"`

	OwnHere  map[string]string `json:"ownHere,omitempty"` // what stays each computer's, and why
	OwnThere map[string]string `json:"ownThere,omitempty"`
}

// SharedCall is between the two servers: shared-list, shared-get, shared-put.
type SharedCall struct {
	Name    string          `json:"name,omitempty"`
	Was     string          `json:"was,omitempty"`
	Content *shared.Content `json:"content,omitempty"`
}

// SharedReply is the answer.
type SharedReply struct {
	Items    map[string]string `json:"items,omitempty"`
	Projects map[string]string `json:"projects,omitempty"` // where each repository came from
	Own      map[string]string `json:"own,omitempty"`      // shared-own
	Content  *shared.Content   `json:"content,omitempty"`
}

type sharer struct {
	s     *Server
	store *shared.Store
	file  string

	mu    sync.Mutex
	on    map[string]*sharedWith // by computer, as saved
	now   map[string]*Sharing    // of those that it is on for
	links map[string]*Client
	wake  map[string]chan struct{}
	fails map[string]failure // by computer, item and how it was
}

// failure is not tried again at once: it can be a big repository.
type failure struct {
	at  time.Time
	why string
}

const failAgain = 10 * time.Minute

type sharedWith struct {
	Base map[string]string `json:"base"` // the hashes when both had the same
	// Projects that are in another folder there, for Claude's memory of them.
	Projects map[string]string `json:"projects,omitempty"`
}

func newSharer(s *Server) *sharer {
	x := &sharer{s: s, store: shared.Here(), file: filepath.Join(claude.StateHome(), "claude-terminus", "sharing.json"),
		on: map[string]*sharedWith{}, now: map[string]*Sharing{}, links: map[string]*Client{}, wake: map[string]chan struct{}{}, fails: map[string]failure{}}
	claude.ReadJSON(x.file, &x.on)
	for id, w := range x.on {
		if w == nil {
			delete(x.on, id)
		} else if w.Base == nil {
			w.Base = map[string]string{}
		}
	}
	return x
}

// save is called with mu held.
func (x *sharer) save() {
	if err := writeJSON(x.file, x.on); err != nil {
		slog.Error("what the computers share was not saved", "error", err)
	}
}

// list is for the Preferences.
func (x *sharer) list() []Sharing {
	out := []Sharing{}
	for _, c := range x.s.others.direct() {
		if !c.Work {
			continue
		}
		x.mu.Lock()
		one := Sharing{ID: c.ID, Name: c.Name, On: x.on[c.ID] != nil}
		if n := x.now[c.ID]; n != nil && one.On {
			one.Differ, one.Problem, one.Same = n.Differ, n.Problem, n.Same
			one.Doing = n.Doing
		}
		one.There = x.links[c.ID] != nil
		x.mu.Unlock()
		out = append(out, one)
	}
	return out
}

// differ is how many items wait for the user.
func (x *sharer) differ() (n int) {
	x.mu.Lock()
	defer x.mu.Unlock()
	for id, s := range x.now {
		if x.on[id] != nil {
			n += len(s.Differ)
		}
	}
	return n
}

// hold keeps a computer the same until its connection is lost.
func (x *sharer) hold(k *Client, id string, every time.Duration, lost <-chan struct{}) {
	wake := make(chan struct{}, 1)
	x.mu.Lock()
	x.links[id], x.wake[id] = k, wake
	x.mu.Unlock()
	defer func() {
		x.mu.Lock()
		defer x.mu.Unlock()
		if x.links[id] == k {
			delete(x.links, id)
			delete(x.wake, id)
		}
	}()
	for {
		if x.isOn(id) {
			x.pass(k, id)
		}
		select {
		case <-time.After(every):
		case <-wake:
		case <-lost:
			return
		}
	}
}

// stop: the computer isn't for work any more.
func (x *sharer) stop(id string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.on[id] != nil {
		delete(x.on, id)
		x.save()
	}
	delete(x.now, id)
}

func (x *sharer) isOn(id string) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.on[id] != nil
}

// theirs are the items there, by the names that they have here, and the projects whose names differ.
func (x *sharer) theirs(k *Client) (items, projects map[string]string, err error) {
	r, err := k.Call(Call{Do: "shared-list"})
	if err != nil {
		return nil, nil, err
	}
	if r.Shared == nil {
		return nil, nil, errors.New("Update Claude Terminus there")
	}
	projects = shared.Match(x.store.Projects(), r.Shared.Projects)
	return shared.Named(r.Shared.Items, projects), projects, nil
}

// match takes the projects' names there. For one that is somewhere else now, nothing was the same yet:
// what isn't in the new place was not removed. mu is held.
func (w *sharedWith) match(projects map[string]string) (changed bool) {
	for name := range w.Base {
		if shared.Translate(name, projects) != shared.Translate(name, w.Projects) {
			delete(w.Base, name)
		}
	}
	changed = !maps.Equal(w.Projects, projects)
	w.Projects = projects
	return changed
}

// pass compares once, and carries over what changed. What comes from there can run code here, or tell
// Claude what to do: it waits for the user, unless they trust that computer.
func (x *sharer) pass(k *Client, id string) {
	r := x.s.others.find(id)
	if r == nil || !r.Work {
		return
	}
	there, projects, err := x.theirs(k)
	if errors.Is(err, ErrLost) {
		return
	}
	var differ []shared.Change
	problem := ""
	if err != nil {
		problem = err.Error()
	} else {
		here := x.store.Items()
		x.mu.Lock()
		if x.now[id] == nil && x.on[id] != nil {
			x.now[id] = &Sharing{}
		}
		w := x.on[id]
		if w == nil { // turned off meanwhile
			x.mu.Unlock()
			return
		}
		if w.match(projects) {
			x.save()
		}
		base := maps.Clone(w.Base)
		x.mu.Unlock()
		same := map[string]string{} // what both have now
		for name, h := range here {
			if there[name] == h && h != shared.Unknown {
				same[name] = h
			}
		}
		for _, c := range shared.Compare(here, there, base) {
			if !r.Trust && (c.Differ || c.ToHere) {
				differ = append(differ, c)
				continue
			}
			if c.Differ {
				if h, err := x.merge(k, c, projects); err == nil {
					same[c.Name] = h
				} else if errors.Is(err, ErrLost) {
					return
				} else {
					differ = append(differ, c)
				}
				continue
			}
			try := id + " " + c.Name + " " + c.Here + " " + c.There
			x.mu.Lock()
			f, failed := x.fails[try]
			if n := x.now[id]; n != nil {
				n.Doing = c.Name
			}
			x.mu.Unlock()
			if failed && time.Since(f.at) < failAgain {
				problem = f.why
				continue
			}
			if err := x.carry(k, c, c.ToHere, projects); errors.Is(err, ErrLost) {
				return
			} else if err != nil {
				if !errors.Is(err, shared.ErrChanged) && err.Error() != shared.ErrChanged.Error() { // else the next pass sees to it
					problem = itemName(c.Name) + ": " + err.Error()
					x.mu.Lock()
					x.fails[try] = failure{time.Now(), problem}
					x.mu.Unlock()
				}
				continue
			}
			same[c.Name] = c.Here
			if c.ToHere {
				same[c.Name] = c.There
			}
		}
		for name := range base {
			if here[name] == "" && there[name] == "" {
				same[name] = ""
			}
		}
		x.agree(id, same)
	}
	x.mu.Lock()
	n := x.now[id]
	if n == nil {
		n = &Sharing{}
		x.now[id] = n
	}
	news := problem != n.Problem || !slices.Equal(n.Differ, differ) || n.Same.IsZero()
	if problem != n.Problem && problem != "" {
		slog.Warn("a computer doesn't share all", "problem", problem)
	}
	n.Problem, n.Differ, n.Doing = problem, differ, ""
	if err == nil {
		n.Same = time.Now()
	}
	x.mu.Unlock()
	if news {
		x.s.changed()
	}
}

// agree keeps what both have the same now; "": neither has it.
func (x *sharer) agree(id string, same map[string]string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	w := x.on[id]
	if w == nil {
		return
	}
	changed := false
	for name, h := range same {
		if w.Base[name] != h {
			changed = true
			if w.Base[name] = h; h == "" {
				delete(w.Base, name)
			}
		}
	}
	if changed {
		x.save()
	}
}

// carry brings one item over, if it still is as it was compared.
func (x *sharer) carry(k *Client, c shared.Change, toHere bool, projects map[string]string) error {
	there := shared.Translate(c.Name, projects)
	if toHere {
		r, err := k.Call(Call{Do: "shared-get", Shared: &SharedCall{Name: there}})
		if err != nil {
			return err
		}
		if r.Shared == nil || r.Shared.Content == nil || r.Shared.Content.Hash() != c.There {
			return shared.ErrChanged
		}
		return x.store.Put(c.Name, c.Here, r.Shared.Content)
	}
	content, err := x.store.Get(c.Name)
	if err != nil {
		return err
	}
	if content.Hash() != c.Here {
		return shared.ErrChanged
	}
	_, err = k.Call(Call{Do: "shared-put", Shared: &SharedCall{Name: there, Was: c.There, Content: content}})
	return err
}

var errNoMerge = errors.New("the user has to choose")

// merge is for what can be put together: the index of a project's memory, which changes with each note.
func (x *sharer) merge(k *Client, c shared.Change, projects map[string]string) (hash string, err error) {
	if c.Here == "" || c.There == "" {
		return "", errNoMerge
	}
	if _, ok := shared.Merge(c.Name, &shared.Content{Files: []shared.File{{}}}, &shared.Content{Files: []shared.File{{}}}); !ok {
		return "", errNoMerge
	}
	here, err := x.store.Get(c.Name)
	if err != nil {
		return "", err
	}
	name := shared.Translate(c.Name, projects)
	r, err := k.Call(Call{Do: "shared-get", Shared: &SharedCall{Name: name}})
	if err != nil {
		return "", err
	}
	if r.Shared == nil || r.Shared.Content == nil {
		return "", errNoMerge
	}
	both, ok := shared.Merge(c.Name, here, r.Shared.Content)
	if !ok {
		return "", errNoMerge
	}
	if _, err := k.Call(Call{Do: "shared-put", Shared: &SharedCall{Name: name, Was: c.There, Content: both}}); err != nil {
		return "", err
	}
	return both.Hash(), x.store.Put(c.Name, c.Here, both)
}

// itemName is "the skill tea".
func itemName(name string) string {
	kind, rest, _ := strings.Cut(name, "/")
	switch kind {
	case "CLAUDE.md":
		return kind
	case "settings":
		return "the setting " + rest
	case "memory":
		return "the memory " + rest
	case "mcp":
		return "the MCP server " + rest
	case "plugins":
		rest, _, _ = strings.Cut(rest, "@")
	}
	return "the " + strings.TrimSuffix(kind, "s") + " " + rest
}

// do is for the calls of the app here.
func (x *sharer) do(c *ShareCall) (*SharePreview, error) {
	if c == nil || !slices.ContainsFunc(x.s.others.direct(), func(k Known) bool { return k.ID == c.ID && k.Work }) {
		return nil, errors.New("This server doesn't share with that computer")
	}
	x.mu.Lock()
	k := x.links[c.ID]
	var projects map[string]string
	if w := x.on[c.ID]; w != nil {
		projects = w.Projects
	}
	x.mu.Unlock()
	if k == nil && c.Do != "off" {
		return nil, errors.New("It is not connected now")
	}
	switch c.Do {
	case "off":
		x.mu.Lock()
		delete(x.on, c.ID)
		delete(x.now, c.ID)
		x.save()
		x.mu.Unlock()
		x.s.changed()
		return nil, nil
	case "on":
		x.mu.Lock()
		if x.on[c.ID] == nil {
			x.on[c.ID] = &sharedWith{Base: map[string]string{}}
			x.save()
		}
		if w := x.wake[c.ID]; w != nil {
			select {
			case w <- struct{}{}:
			default:
			}
		}
		x.mu.Unlock()
		return nil, nil
	case "preview":
		there, _, err := x.theirs(k)
		if err != nil {
			return nil, err
		}
		return &SharePreview{Changes: shared.Compare(x.store.Items(), there, nil)}, nil
	case "own":
		r, err := k.Call(Call{Do: "shared-own"})
		if err != nil {
			return nil, err
		}
		if r.Shared == nil {
			return nil, errors.New("Update Claude Terminus there")
		}
		return &SharePreview{OwnHere: x.store.Own(), OwnThere: r.Shared.Own}, nil
	case "show":
		here, err := x.store.Get(c.Name)
		if err != nil {
			return nil, err
		}
		r, err := k.Call(Call{Do: "shared-get", Shared: &SharedCall{Name: shared.Translate(c.Name, projects)}})
		if err != nil {
			return nil, err
		}
		if r.Shared == nil {
			return nil, errors.New("Update Claude Terminus there")
		}
		return &SharePreview{Here: here, There: r.Shared.Content}, nil
	case "take": // all that the user saw in the list, and that is still like that
		x.mu.Lock()
		var all []shared.Change
		if n := x.now[c.ID]; n != nil {
			for _, d := range n.Differ {
				if d.ToHere && slices.Contains(c.All, d) {
					all = append(all, d)
				}
			}
		}
		x.mu.Unlock()
		same := map[string]string{}
		var failed error
		for _, d := range all {
			if err := x.carry(k, d, true, projects); err != nil {
				failed = fmt.Errorf("%s: %w", itemName(d.Name), err)
				continue
			}
			same[d.Name] = d.There
		}
		x.agree(c.ID, same)
		x.mu.Lock()
		if n := x.now[c.ID]; n != nil {
			n.Differ = slices.DeleteFunc(slices.Clone(n.Differ), func(d shared.Change) bool { _, ok := same[d.Name]; return ok })
		}
		x.mu.Unlock()
		x.s.changed()
		return nil, failed
	case "here", "there":
		x.mu.Lock()
		var change *shared.Change
		if n := x.now[c.ID]; n != nil {
			if i := slices.IndexFunc(n.Differ, func(d shared.Change) bool { return d.Name == c.Name }); i >= 0 {
				d := n.Differ[i]
				change = &d
			}
		}
		x.mu.Unlock()
		if change == nil {
			return nil, errors.New("There is nothing to choose any more")
		}
		if err := x.carry(k, *change, c.Do == "there", projects); err != nil {
			return nil, err
		}
		hash := change.Here
		if c.Do == "there" {
			hash = change.There
		}
		x.agree(c.ID, map[string]string{change.Name: hash})
		x.mu.Lock()
		if n := x.now[c.ID]; n != nil {
			n.Differ = slices.DeleteFunc(slices.Clone(n.Differ), func(d shared.Change) bool { return d.Name == c.Name })
		}
		x.mu.Unlock()
		x.s.changed()
		return nil, nil
	}
	return nil, errors.New("Unknown call about what is shared")
}

// sharedCall is what the main server asks of this one.
func (s *Server) sharedCall(k *conn, c *Call) (*SharedReply, error) {
	s.main.mu.Lock()
	ok := s.main.k == k
	s.main.mu.Unlock()
	if !ok {
		return nil, errors.New("Only the main server can share these")
	}
	if c.Do == "shared-list" {
		return &SharedReply{Items: s.sharer.store.Items(), Projects: s.sharer.store.Projects()}, nil
	}
	if c.Do == "shared-own" {
		return &SharedReply{Own: s.sharer.store.Own()}, nil
	}
	if c.Shared == nil {
		return nil, errors.New("No item was named")
	}
	if c.Do == "shared-get" {
		content, err := s.sharer.store.Get(c.Shared.Name)
		return &SharedReply{Content: content}, err
	}
	return &SharedReply{}, s.sharer.store.Put(c.Shared.Name, c.Shared.Was, c.Shared.Content)
}
