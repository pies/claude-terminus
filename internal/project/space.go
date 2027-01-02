package project

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"
)

// Space is a project with its tabs, or the tabs of a window without a name. The server keeps them,
// so that every client shows the same ones. Where a tab is in a window is that client's business.
type Space struct {
	ID      string   `json:"id"`
	Seq     int64    `json:"seq,omitempty"` // its last change; to change it, what the client has
	Project *Project `json:"project,omitempty"`
	Closed  int64    `json:"closed,omitempty"` // when the desktop app closed it; 0: it is open there
	Tabs    []Tab    `json:"tabs,omitempty"`
	Groups  []Group  `json:"groups,omitempty"` // those that its tabs are in, in the tabs' order
}

// Group is a group of tabs, as in a browser.
type Group struct {
	ID     string `json:"id"`
	Name   string `json:"name,omitempty"`
	Color  string `json:"color,omitempty"`  // one of GroupColors
	Folded bool   `json:"folded,omitempty"` // only its name shows
}

// GroupColors are the colours a group can have; new groups get them in turn.
var GroupColors = []string{"blue", "green", "yellow", "orange", "red", "purple", "pink", "grey"}

// UsedGroups are the groups that these tabs are in, in the tabs' order.
func UsedGroups(tabs []Tab, find func(id string) (Group, bool)) []Group {
	var out []Group
	for _, t := range tabs {
		if t.Group == "" || slices.ContainsFunc(out, func(g Group) bool { return g.ID == t.Group }) {
			continue
		}
		if g, ok := find(t.Group); ok {
			out = append(out, g)
		}
	}
	return out
}

// Ungrouped is the space as a server knows it that is too old for groups.
func (s Space) Ungrouped() Space {
	s.Groups, s.Tabs = nil, slices.Clone(s.Tabs)
	for i := range s.Tabs {
		s.Tabs[i].Group = ""
	}
	return s
}

// Tab is a conversation, or a file if that is set.
type Tab struct {
	Key      string   `json:"key,omitempty"` // names it, also when its session changes with /clear
	Group    string   `json:"group,omitempty"`
	Icon     string   `json:"icon,omitempty"`
	AutoIcon bool     `json:"autoIcon,omitempty"` // Claude chooses it
	NoIcon   bool     `json:"noIcon,omitempty"`   // the user wants none
	IconFor  string   `json:"iconFor,omitempty"`  // the conversation Claude chose it for
	Messages bool     `json:"messages,omitempty"` // only the messages: the tool calls are hidden
	Draft    string   `json:"draft,omitempty"`    // in the prompt
	Pictures []string `json:"pictures,omitempty"` // of the prompt: files in drafts/
	ID       string   `json:"id,omitempty"`
	Computer string   `json:"computer,omitempty"` // another one that it runs on
	File     string   `json:"file,omitempty"`
	Cwd      string   `json:"cwd"`
	Account  string   `json:"account,omitempty"`
	Model    string   `json:"model,omitempty"`
	Mode     string   `json:"mode,omitempty"`
	Title    string   `json:"title,omitempty"`
	Color    string   `json:"color,omitempty"`
	Effort   string   `json:"effort,omitempty"`
	NoThink  bool     `json:"noThinking,omitempty"`
	Dirs     []string `json:"dirs,omitempty"`
	Fork     string   `json:"fork,omitempty"` // until the session has a transcript of its own
	At       string   `json:"at,omitempty"`
	Side     *Side    `json:"side,omitempty"`
	Todo     bool     `json:"todo,omitempty"` // the To Do tab, before it was a tool window
}

// Side says that a tab is a side session, and of which one.
type Side struct {
	Of      string `json:"of"`      // that tab's Key
	Session string `json:"session"` // what it had then
	Told    bool   `json:"told,omitempty"`
	// What it goes on from (claude.Side), until its first message takes that along:
	Question string `json:"question,omitempty"`
	Answer   string `json:"answer,omitempty"`
}

// Defaults are what new sessions start with, where their project says nothing else.
type Defaults struct {
	Account   string `json:"account,omitempty"`
	Mode      string `json:"mode,omitempty"`
	AutoIcons bool   `json:"autoIcons,omitempty"` // Claude chooses the icons of tabs without one
}

// Same is whether two are the same but for Seq.
func (s Space) Same(o Space) bool {
	s.Seq, o.Seq = 0, 0
	a, _ := json.Marshal(s)
	b, _ := json.Marshal(o)
	return string(a) == string(b)
}

// Merge gives a space that has what both sides changed since base. Where both changed the same,
// mine counts; a tab that either closed is closed.
func Merge(base, mine, theirs Space) Space {
	out := mine
	out.Seq = theirs.Seq
	out.Closed = pick(base.Closed, mine.Closed, theirs.Closed)
	switch {
	case mine.Project == nil || theirs.Project == nil:
		out.Project = pick(base.Project, mine.Project, theirs.Project)
	default:
		was := Project{}
		if base.Project != nil {
			was = *base.Project
		}
		p := fields(was, *mine.Project, *theirs.Project)
		p.Sessions = slices.Clone(theirs.Project.Sessions)
		for _, id := range mine.Project.Sessions {
			if !slices.Contains(was.Sessions, id) {
				p.Remember(id)
			}
		}
		out.Project = &p
	}
	out.Tabs = mergeTabs(base.Tabs, mine.Tabs, theirs.Tabs)
	out.Groups = UsedGroups(out.Tabs, func(id string) (Group, bool) {
		was, _ := groupIn(base.Groups, id)
		m, here := groupIn(mine.Groups, id)
		t, there := groupIn(theirs.Groups, id)
		switch {
		case here && there:
			return fields(was, m, t), true
		case there:
			return t, true
		}
		return m, here
	})
	return out
}

func groupIn(groups []Group, id string) (Group, bool) {
	if i := slices.IndexFunc(groups, func(g Group) bool { return g.ID == id }); i >= 0 {
		return groups[i], true
	}
	return Group{}, false
}

// MergeDefaults is Merge for them.
func MergeDefaults(base, mine, theirs Defaults) Defaults { return fields(base, mine, theirs) }

func pick[T any](base, mine, theirs T) T {
	if reflect.DeepEqual(base, mine) {
		return theirs
	}
	return mine
}

// fields merges two structs field by field, as JSON has them.
func fields[T any](base, mine, theirs T) T {
	read := func(v T) map[string]any {
		out := map[string]any{}
		data, _ := json.Marshal(v)
		json.Unmarshal(data, &out)
		return out
	}
	b, m, t := read(base), read(mine), read(theirs)
	all := maps.Clone(t)
	maps.Copy(all, m)
	for name := range all {
		if v := pick(b[name], m[name], t[name]); v != nil {
			all[name] = v
		} else {
			delete(all, name)
		}
	}
	var out T
	data, _ := json.Marshal(all)
	json.Unmarshal(data, &out)
	return out
}

func mergeTabs(base, mine, theirs []Tab) []Tab {
	find := func(in []Tab, key string) *Tab {
		if i := slices.IndexFunc(in, func(t Tab) bool { return t.Key == key }); i >= 0 {
			return &in[i]
		}
		return nil
	}
	order := func(of, only []Tab) (keys []string) {
		for _, t := range of {
			if find(only, t.Key) != nil {
				keys = append(keys, t.Key)
			}
		}
		return keys
	}
	// The order is mine if I changed it, else theirs; what only the other has comes after what it
	// comes after there.
	first, second := theirs, mine
	if !slices.Equal(order(mine, base), order(base, mine)) {
		first, second = mine, theirs
	}
	var out []Tab
	for _, t := range first {
		if other := find(second, t.Key); other != nil {
			was := Tab{}
			if b := find(base, t.Key); b != nil {
				was = *b
			}
			out = append(out, fields(was, *find(mine, t.Key), *find(theirs, t.Key)))
		} else if find(base, t.Key) == nil { // new
			out = append(out, t)
		}
	}
	for i, t := range second {
		if find(first, t.Key) != nil || find(base, t.Key) != nil {
			continue
		}
		at := 0
		for j := i - 1; j >= 0; j-- {
			if k := slices.IndexFunc(out, func(o Tab) bool { return o.Key == second[j].Key }); k >= 0 {
				at = k + 1
				break
			}
		}
		out = slices.Insert(out, at, t)
	}
	return out
}
