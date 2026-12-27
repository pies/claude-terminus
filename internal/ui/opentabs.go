package ui

import (
	"cmp"
	"path/filepath"
	"slices"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/project"
)

const listedTabs = 8 // open tabs that Open a Session shows before anything is searched for

// openTab is a tab that Open a Session can go to: a conversation or a file, in any window or
// in a project that is closed now.
type openTab struct {
	info  claude.SessionInfo // without an ID: a file's
	file  string
	icon  string // an emoji
	place string // the window or project it is in
	run   func() // goes to it
}

func (t openTab) title() string {
	if t.icon != "" && t.icon != project.Mascot {
		return t.icon + " " + t.info.Title
	}
	return t.info.Title
}

func (t openTab) score(query string) int {
	return matchFields(query, t.info.Title, append(sessionFields(&t.info), field{t.place, 6}, field{t.file, 3}))
}

// openTabs are the tabs of all windows and closed projects, this window's first, without the one
// that shows.
func (w *Window) openTabs() []openTab {
	a := w.app
	var out []openTab
	windows := []*Window{w}
	for _, o := range a.windows {
		if o != w {
			windows = append(windows, o)
		}
	}
	for _, o := range windows {
		place := "Another window"
		if o == w {
			place = "This window"
		} else if o.project != nil {
			place = o.project.Label()
		}
		for _, t := range o.tabs() {
			if o == w && t == w.tab() {
				continue
			}
			found := openTab{place: place, run: func() { a.focus(t) }}
			found.info.Title, found.info.Cwd = t.Label(), t.folder()
			switch t := t.(type) {
			case *Conversation:
				found.info.ID, found.icon = t.S.ID, t.icon
				if t.computer != nil {
					found.info.Cwd = t.place()
				}
			case *fileView:
				found.file = t.path
			}
			out = append(out, found)
		}
	}
	open := a.openIDs()
	for _, st := range a.closed {
		for _, t := range st.Layout.all() {
			if !t.Todo && (t.File != "" || !slices.Contains(open, t.ID)) {
				out = append(out, a.parkedTab(st.Project, t))
			}
		}
	}
	return out
}

// parkedTab is a tab of a closed project. Going to it opens the project.
func (a *App) parkedTab(p *project.Project, t tabState) openTab {
	found := openTab{file: t.File, icon: t.Icon, place: p.Label() + " (closed)"}
	found.info = claude.SessionInfo{ID: t.ID, Cwd: t.Cwd, Title: cmp.Or(t.Title, claude.Base(t.Cwd))}
	if t.File != "" {
		found.info.ID, found.info.Title = "", filepath.Base(t.File)
	}
	found.run = func() {
		a.openProject(p.Name)
		w := a.projectWindow(p.Name)
		if w == nil {
			return
		}
		for _, o := range w.tabs() {
			c, _ := o.(*Conversation)
			f, _ := o.(*fileView)
			if t.File != "" && f != nil && f.path == t.File || t.File == "" && c != nil && c.S.ID == t.ID {
				a.focus(o)
				return
			}
		}
	}
	return found
}

// withSessions adds what the sessions' files say to the tabs: the first prompt, and when they
// were used last. The latest come first.
func withSessions(tabs []openTab, sessions []*claude.SessionInfo) {
	byID := map[string]*claude.SessionInfo{}
	for _, i := range sessions {
		byID[i.ID] = i
	}
	for n := range tabs {
		if i := byID[tabs[n].info.ID]; i != nil {
			tabs[n].info.Prompt, tabs[n].info.Time = i.Prompt, i.Time
		}
	}
	slices.SortStableFunc(tabs, func(a, b openTab) int { return b.info.Time.Compare(a.info.Time) })
}
