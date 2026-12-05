package ui

import (
	"path/filepath"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/project"
)

// Claude Terminal's state, as much of it as is copied: its projects, with their tabs.
type terminalState struct {
	Windows []struct {
		Root     *terminalNode   `json:"root"`
		Name     string          `json:"name"`
		Settings terminalProject `json:"settings"`
	} `json:"windows"`
	Projects []struct {
		Name     string          `json:"name"`
		Root     *terminalNode   `json:"root"`
		Settings terminalProject `json:"settings"`
	} `json:"projects"`
}

type terminalNode struct {
	Split    string          `json:"split"`
	Ratio    float64         `json:"ratio"`
	Children []*terminalNode `json:"children"`
	Group    []terminalTab   `json:"group"`
	Selected int             `json:"selected"`
}

type terminalTab struct {
	Cwd     string `json:"cwd"`
	Session string `json:"session_id"`
	Title   string `json:"title"`
	Account string `json:"account"`
	Mode    string `json:"mode"`
	Active  bool   `json:"active"`
}

type terminalProject struct {
	Folder   string   `json:"folder"`
	Vault    *bool    `json:"vault"`
	Icon     string   `json:"icon"`
	Account  string   `json:"account"`
	Sessions []string `json:"sessions"`
}

func (n *terminalNode) layout() *layoutState {
	switch {
	case n == nil:
		return nil
	case len(n.Children) == 2:
		return &layoutState{Split: n.Split, Ratio: n.Ratio, Sides: []*layoutState{n.Children[0].layout(), n.Children[1].layout()}}
	}
	st := &layoutState{Selected: n.Selected}
	for _, t := range n.Group {
		if t.Session == "" || !claude.IsDir(t.Cwd) {
			continue
		}
		st.Tabs = append(st.Tabs, tabState{ID: t.Session, Cwd: t.Cwd, Title: t.Title, Account: t.Account, Mode: t.Mode})
		st.Active = st.Active || t.Active
	}
	return st
}

// terminalProjects are Claude Terminal's projects that the app does not have: those with an
// open window, and the others.
func (a *App) terminalProjects(have func(name string) bool) (open, closed []windowState) {
	var st terminalState
	if !claude.ReadJSON(filepath.Join(claude.StateHome(), "claude-terminal", "state.json"), &st) {
		return nil, nil
	}
	from := func(name string, s terminalProject, root *terminalNode) (windowState, bool) {
		if name == "" || have(name) {
			return windowState{}, false
		}
		p := &project.Project{Name: name, Icon: s.Icon, Folder: s.Folder, Account: s.Account, Sessions: s.Sessions, Vault: s.Vault}
		return windowState{Project: p, Width: 1400, Height: 900, Layout: root.layout()}, true
	}
	for _, w := range st.Windows {
		if ws, ok := from(w.Name, w.Settings, w.Root); ok {
			open = append(open, ws)
		}
	}
	for _, p := range st.Projects {
		if ws, ok := from(p.Name, p.Settings, p.Root); ok {
			closed = append(closed, ws)
		}
	}
	return open, closed
}
