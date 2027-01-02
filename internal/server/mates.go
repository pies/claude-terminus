package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"terminus/internal/claude"
)

// Sessions of one project work in the same files. Each is told of the others with a prompt: what
// they are for and what they changed, so that it doesn't take their work for a stranger's.

const (
	mateFiles = 12  // the files last changed that the others hear of
	matePart  = 200 // characters of its last prompt
)

// mate is what the others can know of a session.
type mate struct {
	id, title, root string
	about           string // its last prompt; "": nothing was said yet
	files           []string
	working         bool
	clashes         []clash // that it wasn't told of yet
	warned          []clash // in this turn
}

// clash is a file that two sessions which work at the same time both changed.
type clash struct{ file, other string } // other is a session's ID

// mates has those of this server. Its mu is taken with a session's held, and no other one after it.
type mates struct {
	mu  sync.Mutex
	all map[*Session]mate
}

func newMates() *mates { return &mates{all: map[*Session]mate{}} }

func (m *mates) set(h *Session, now mate) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now.files = slices.Clone(now.files)
	if had := m.all[h]; now.working { // (else its next prompt tells it)
		now.clashes, now.warned = had.clashes, had.warned
	}
	m.all[h] = now
}

// clash notes that h changed a file: if another one that works in the same folder changed it too, both
// are to know. Once in a turn is enough.
func (m *mates) clash(h *Session, file string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	me := m.all[h]
	for o, x := range m.all {
		if o == h || x.id == me.id || !x.working || x.root == "" || x.root != me.root || !slices.Contains(x.files, file) {
			continue
		}
		for s, c := range map[*Session]clash{h: {file, x.id}, o: {file, me.id}} {
			if now := m.all[s]; !slices.Contains(now.warned, c) {
				now.warned = append(slices.Clone(now.warned), c)
				now.clashes = append(slices.Clone(now.clashes), c)
				m.all[s] = now
			}
		}
	}
}

// clashNote is what a working session is to be told at once; "": nothing.
func (m *mates) clashNote(h *Session) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	me := m.all[h]
	if len(me.clashes) == 0 {
		return ""
	}
	type told struct {
		File  string `json:"file"`
		Title string `json:"otherSession"`
		About string `json:"itsLastPrompt"`
	}
	var all []told
	for _, c := range me.clashes {
		for _, x := range m.all {
			if x.id == c.other {
				all = append(all, told{c.file, x.title, x.about})
			}
		}
	}
	me.clashes = nil
	m.all[h] = me
	if len(all) == 0 {
		return ""
	}
	data, _ := json.Marshal(all)
	return "<other-sessions>From Terminus, the app this runs in, not from the user. Another session of the user's is working in this folder right now, " +
		"and you both changed the same file. Before you change it again, read it again. Keep the other one's changes, and don't commit them as yours. " +
		"If you can't both go on, stop and tell the user.\n" + string(data) + "</other-sessions>"
}

func (m *mates) drop(h *Session) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.all, h)
}

// kin is how another session's tab belongs to this one's: "" if they are not in one group.
type kin func(id, other string) string

// mateTold is one of the others, as Claude reads it.
type mateTold struct {
	Title      string   `json:"title,omitempty"`
	Relation   string   `json:"relation,omitempty"`
	Folder     string   `json:"folder,omitempty"` // if it is another one
	Branch     string   `json:"branch,omitempty"` // of its own worktree
	Working    bool     `json:"workingNow"`
	LastPrompt string   `json:"lastPrompt"`
	Changed    []string `json:"changedFiles,omitempty"`
	Transcript string   `json:"transcript,omitempty"`
}

// others are those that work where h does, or are in one group with it.
func (m *mates) others(h *Session, kin kin) (out []mateTold) {
	m.mu.Lock()
	me := m.all[h]
	var all []mate
	for o, x := range m.all {
		if o != h && x.about != "" && x.id != me.id {
			all = append(all, x)
		}
	}
	m.mu.Unlock()
	slices.SortFunc(all, func(a, b mate) int { return strings.Compare(a.id, b.id) })
	for _, x := range all {
		t := mateTold{Title: x.title, Relation: kin(me.id, x.id), Working: x.working, LastPrompt: x.about}
		switch {
		case x.root != "" && x.root == me.root:
		case t.Relation != "":
			t.Folder = x.root
			if _, dir := treeAt(x.root); dir != "" {
				t.Branch = branchIn(dir)
			}
		default:
			continue
		}
		for _, f := range x.files {
			if in, err := filepath.Rel(me.root, f); err == nil && filepath.IsLocal(in) {
				f = in
			}
			t.Changed = append(t.Changed, f)
		}
		if t.Relation != "" {
			t.Transcript = claude.FindTranscript(x.id)
		}
		out = append(out, t)
	}
	return out
}

// matesNote is what goes with a prompt; "": nothing that the session doesn't know.
func (h *Session) matesNote() string {
	if h.mates == nil {
		return ""
	}
	h.share()
	all := h.mates.others(h, h.kin)
	if len(all) == 0 {
		return ""
	}
	known := slices.Clone(all)
	for i := range known {
		known[i].Working = false // that alone is no news
	}
	key, _ := json.Marshal(known)
	if string(key) == h.matesTold {
		return ""
	}
	h.matesTold = string(key)
	data, _ := json.Marshal(all) // (it escapes < and >)
	return "<other-sessions>From Terminus, the app this runs in, not from the user. The user has other sessions open that work in the same " +
		"project, and mostly in the same files. Changes and commits that you didn't make may be theirs: don't undo them, or commit them as yours, " +
		"unless the user asks for that. Before you change a file that one of them is changing, read it again, and tell the user if you would get in each " +
		"other's way. One with a folder works in that one instead, and one with a branch has it checked out there: its changes are not in your files until the branch " +
		"is merged. A transcript, if given, shows what that session did, should you need it. Don't bring this up where it doesn't matter.\n" +
		string(data) + "</other-sessions>"
}

// share tells the others how it is now. mu is held.
func (h *Session) share() {
	if h.mates == nil || h.closed {
		return
	}
	h.mate.id, h.mate.title, h.mate.working = h.s.ID, h.s.Title, h.s.Busy
	if h.s.Cwd != h.mateCwd {
		h.mateCwd, h.mate.root = h.s.Cwd, projectRoot(h.s.Cwd)
	}
	h.mates.set(h, h.mate)
}

// asked notes what the session is for now.
func (h *Session) asked(text string) {
	if text = strings.Join(strings.Fields(text), " "); text == "" || strings.HasPrefix(text, "/") {
		return
	}
	if r := []rune(text); len(r) > matePart {
		text = string(r[:matePart]) + "…"
	}
	h.mate.about = text
}

// changedFiles notes what a tool call changed, the last ones first.
func (h *Session) changedFiles(changes []claude.Change) {
	for _, c := range changes {
		files := slices.DeleteFunc(h.mate.files, func(f string) bool { return f == c.Path })
		h.mate.files = append([]string{c.Path}, files[:min(len(files), mateFiles-1)]...)
	}
	if len(changes) == 0 || h.mates == nil {
		return
	}
	h.share()
	for _, c := range changes {
		h.mates.clash(h, c.Path)
	}
}

// projectRoot is the folder of the Git repository or worktree that cwd is in, or cwd itself. The
// home folder is no project: what runs there has nothing in common.
func projectRoot(cwd string) string {
	home, _ := os.UserHomeDir()
	for dir := filepath.Clean(cwd); dir != home && dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return dir
		}
	}
	if filepath.Clean(cwd) == home {
		return ""
	}
	return filepath.Clean(cwd)
}

const kinMain = "the main session of this one: this is its child"

// kin is how the tab of another session belongs to this one's.
func (p *spaces) kin(id, other string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, s := range p.all.Spaces {
		group, first := "", map[string]string{}
		for _, t := range s.Tabs {
			if t.Group != "" && first[t.Group] == "" {
				first[t.Group] = t.ID
			}
			if t.ID == id && t.Computer == "" {
				group = t.Group
			}
		}
		if group == "" {
			continue
		}
		for _, t := range s.Tabs {
			if t.ID != other || t.Computer != "" || t.Group != group {
				continue
			}
			switch first[group] {
			case other:
				return kinMain
			case id:
				return "a child of this session"
			}
			return "another child of the same main session"
		}
	}
	return ""
}
