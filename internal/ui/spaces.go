package ui

import (
	"cmp"
	"log/slog"
	"maps"
	"slices"
	"time"

	"terminus/internal/project"
	"terminus/internal/server"
)

// The server keeps the projects and their tabs, for every client (internal/server/spaces.go). The app
// has them in state.json too, with where each tab is in a window, and shows them from there at the
// start. What changed here goes to the server, what changed there comes from it, and where both did,
// project.Merge puts them together: for that the app remembers what they last agreed on.

type spaceSync struct {
	epoch    string
	defaults project.Defaults
	known    map[string]project.Space // as the server has them, by ID; what is there is in the app too

	on      bool // the server has said what it has
	groups  bool // it keeps the groups of tabs too
	sending bool
	held    []*server.Workspace // came meanwhile
	retryAt time.Time
	quiet   bool // a tab closes because the server says so: no questions
}

// syncState is it in state.json, together with the tabs: one without the other would look as if the
// user had closed what came from the server, or the other way round.
type syncState struct {
	Epoch    string           `json:"epoch"`
	Defaults project.Defaults `json:"defaults"`
	Spaces   []project.Space  `json:"spaces"`
}

func (y *spaceSync) load(st *syncState) {
	y.known = map[string]project.Space{}
	if st != nil {
		y.epoch, y.defaults = st.Epoch, st.Defaults
		for _, s := range st.Spaces {
			y.known[s.ID] = s
		}
	}
}

func (y *spaceSync) state() *syncState {
	if y.epoch == "" {
		return nil
	}
	return &syncState{y.epoch, y.defaults, slices.SortedFunc(maps.Values(y.known), func(a, b project.Space) int { return cmp.Compare(a.ID, b.ID) })}
}

func newKey() string { return newID()[:18] }

// named gives the window and its tabs their names, if they are from before they had any.
func (st *windowState) named() {
	if st.ID == "" {
		st.ID = newID()
	}
	st.Layout.named()
}

func (st *layoutState) named() {
	if st == nil {
		return
	}
	for i := range st.Tabs {
		if st.Tabs[i].Key == "" {
			st.Tabs[i].Key = newKey()
		}
	}
	for _, s := range st.Sides {
		s.named()
	}
}

// space is what of a window the server keeps.
func (st *windowState) space() project.Space {
	s := project.Space{ID: st.ID, Closed: st.Closed, Tabs: st.Layout.all(), Groups: st.Groups}
	if st.Project != nil {
		p := *st.Project
		p.Sessions = slices.Clone(p.Sessions)
		s.Project = &p
	}
	return s
}

func spacesOf(st *state) map[string]project.Space {
	out := map[string]project.Space{}
	for i := range st.Closed {
		out[st.Closed[i].ID] = st.Closed[i].space()
	}
	for i := range st.Windows {
		if s := st.Windows[i].space(); s.Project != nil || len(s.Tabs) > 0 {
			s.Closed = 0
			out[s.ID] = s
		}
	}
	return out
}

func (a *App) defaults() project.Defaults {
	return project.Defaults{Account: a.account, Mode: newMode, AutoIcons: autoTabIcons}
}

// getSpaces has a new connection's server tell what it has, and from then on what changes.
func (l *link) getSpaces() {
	l.mu.Lock()
	k := l.client
	l.mu.Unlock()
	if k == nil || !k.Projects {
		return
	}
	idle(func() { theApp.sync.groups = k.Groups })
	if _, err := k.Call(server.Call{Do: "spaces"}); err != nil {
		slog.Warn("no projects from the server", "error", err)
	}
}

// takeSpaces takes in what the server says.
func (a *App) takeSpaces(w *server.Workspace) {
	if a.frozen {
		return
	}
	if a.transferring() { // a tab that is dragged is nowhere now
		after(500, func() bool { a.takeSpaces(w); return false })
		return
	}
	y := &a.sync
	if y.sending {
		// It can be about what is being sent. Until the answer to that is there, a tab that was
		// closed since would look as if it was new there, and come back.
		y.held = append(y.held, w)
		return
	}
	y.on = true
	if w.Epoch != y.epoch {
		y.load(&syncState{Epoch: w.Epoch})
	}
	here := spacesOf(a.state())
	for _, theirs := range w.Spaces {
		base, had := y.known[theirs.ID]
		if had && base.Seq >= theirs.Seq {
			continue
		}
		mine, have := here[theirs.ID]
		switch {
		case have:
			if now := project.Merge(base, mine, theirs); !now.Same(mine) {
				a.changeSpace(mine, now)
			}
		case !had:
			a.addSpace(theirs)
		} // else it was closed here: the server is told
		y.known[theirs.ID] = theirs
	}
	maps.DeleteFunc(y.known, func(id string, _ project.Space) bool { return !slices.Contains(w.IDs, id) })
	if w.Kept {
		now := project.MergeDefaults(y.defaults, a.defaults(), w.Defaults)
		a.account, newMode, autoTabIcons = now.Account, now.Mode, now.AutoIcons
	}
	y.defaults = w.Defaults
	a.Save() // which sends what is still different
}

// addSpace is for one that came to be elsewhere: a project is there to be opened.
func (a *App) addSpace(s project.Space) {
	st := windowState{ID: s.ID, Project: s.Project, Closed: s.Closed, Groups: s.Groups, Layout: &layoutState{Tabs: s.Tabs}}
	switch {
	case s.Project != nil:
		if s.Closed == 0 {
			st.Closed = time.Now().Unix()
		}
		a.closed = append([]windowState{st}, a.closed...)
	case len(s.Tabs) > 0:
		a.newWindow().restore(st)
	}
}

// changeSpace changes a window, or a closed project, from was to now.
func (a *App) changeSpace(was, now project.Space) {
	a.knowGroups(now.Groups)
	for i := range a.closed {
		if a.closed[i].ID == was.ID {
			a.closed[i].Groups = now.Groups
			a.closed[i].Project = now.Project
			a.closed[i].Layout = a.closed[i].Layout.with(now.Tabs)
			return
		}
	}
	i := slices.IndexFunc(a.windows, func(w *Window) bool { return w.id == was.ID })
	if i < 0 {
		return
	}
	w := a.windows[i]
	switch p := now.Project; {
	case p == nil:
		w.project = nil
	case w.project == nil:
		w.project = p
	default:
		account := w.project.Account
		*w.project = *p // dialogs have it too
		w.project.Account = account
		w.setAccount(p.Account)
	}
	w.showProject()
	w.changeTabs(was.Tabs, now.Tabs)
	w.showTitle()
}

func (w *Window) byKey(key string) tab {
	for _, t := range w.tabs() {
		if t.state().Key == key {
			return t
		}
	}
	return nil
}

func (w *Window) changeTabs(was, now []tabState) {
	find := func(in []tabState, key string) int {
		return slices.IndexFunc(in, func(t tabState) bool { return t.Key == key })
	}
	y := &w.app.sync
	shut := func(t tab) {
		y.quiet = true
		t.in().view.ClosePage(t.in().view.Page(t))
		y.quiet = false
	}
	for i, t := range now {
		at := find(was, t.Key)
		if at < 0 { // new: after the one it comes after
			p, pos := w.firstPane(), -1
			if i > 0 {
				if before := w.byKey(now[i-1].Key); before != nil {
					p = before.in()
					pos = p.view.PagePosition(p.view.Page(before)) + 1
				}
			}
			p.restoreAt(t, pos)
			continue
		}
		if here := w.byKey(t.Key); here != nil && was[at].Group != t.Group {
			here.setGroup(w.app.group(t.Group))
		}
		c, _ := w.byKey(t.Key).(*Conversation)
		old := was[at]
		old.Group = t.Group
		switch {
		case c == nil || project.Space.Same(project.Space{Tabs: []tabState{old}}, project.Space{Tabs: []tabState{t}}):
		case c.opened:
			c.take(old, t)
		default: // it is made anew
			p := c.in()
			pos := p.view.PagePosition(p.view.Page(c))
			if p.restoreAt(t, pos+1) != nil {
				c.goesOn, c.replaced = true, true
				shut(c)
			}
		}
	}
	for _, t := range was {
		if find(now, t.Key) < 0 {
			if gone := w.byKey(t.Key); gone != nil {
				shut(gone)
			}
		}
	}
	w.app.regroup()
}

// take changes an open tab. What belongs to its session comes with that.
func (c *Conversation) take(was, now tabState) {
	if was.Draft != now.Draft {
		c.setPrompt(now.Draft, true)
	}
	if !slices.Equal(was.Pictures, now.Pictures) {
		c.images = loadPictures(now.Pictures)
		c.showImages()
	}
	if was.Messages != now.Messages {
		c.onlyMessages(now.Messages)
	}
	if was.Icon != now.Icon || was.AutoIcon != now.AutoIcon || was.NoIcon != now.NoIcon || was.IconFor != now.IconFor {
		c.icon, c.autoIcon, c.noIcon, c.iconSession = now.Icon, now.AutoIcon, now.NoIcon, now.IconFor
		c.Changed()
	}
}

// with is the layout with these tabs: each stays where it is, a new one comes after the one before it.
func (st *layoutState) with(tabs []tabState) *layoutState {
	if st == nil {
		return &layoutState{Tabs: tabs}
	}
	out := st.only(tabs)
	for i, t := range tabs {
		if slices.ContainsFunc(st.all(), func(o tabState) bool { return o.Key == t.Key }) {
			continue
		}
		before := ""
		if i > 0 {
			before = tabs[i-1].Key
		}
		if !out.insert(t, before) {
			out.insert(t, "")
		}
	}
	return out
}

// only is the layout with those of its tabs that are in tabs, as they are there.
func (st *layoutState) only(tabs []tabState) *layoutState {
	out := *st
	out.Tabs, out.Sides, out.Selected = nil, nil, 0
	for i, t := range st.Tabs {
		if j := slices.IndexFunc(tabs, func(o tabState) bool { return o.Key == t.Key }); j >= 0 {
			if i <= st.Selected {
				out.Selected = len(out.Tabs)
			}
			out.Tabs = append(out.Tabs, tabs[j])
		}
	}
	for _, s := range st.Sides {
		out.Sides = append(out.Sides, s.only(tabs))
	}
	return &out
}

// insert puts a tab after the one with this key; "": first of all.
func (st *layoutState) insert(t tabState, after string) bool {
	if len(st.Sides) > 0 {
		return slices.ContainsFunc(st.Sides, func(s *layoutState) bool { return s.insert(t, after) })
	}
	at := 0
	if after != "" {
		at = slices.IndexFunc(st.Tabs, func(o tabState) bool { return o.Key == after }) + 1
		if at == 0 {
			return false
		}
	}
	if at <= st.Selected && len(st.Tabs) > 0 {
		st.Selected++
	}
	st.Tabs = slices.Insert(st.Tabs, at, t)
	return true
}

// sendSpaces has the server take what is different here.
func (a *App) sendSpaces(st *state) {
	y := &a.sync
	if !y.on || y.sending || a.frozen || time.Now().Before(y.retryAt) {
		return
	}
	calls := y.calls(spacesOf(st), a.defaults())
	if len(calls) == 0 {
		return
	}
	y.sending = true
	epoch := y.epoch
	go func() {
		var failed error
		for _, c := range calls {
			r, err := a.link.ask(c)
			if err != nil && !server.IsChanged(err) { // (then news of that is on its way)
				failed = err
				break
			}
			idle(func() {
				if err == nil && y.epoch == epoch {
					y.sent(c, r)
				}
			})
		}
		idle(func() {
			y.sending = false
			held := y.held
			y.held = nil
			defer func() {
				for _, w := range held {
					a.takeSpaces(w)
				}
			}()
			if failed != nil {
				slog.Warn("the projects were not sent to the server", "error", failed)
				y.retryAt = time.Now().Add(20 * time.Second)
				after(21_000, func() bool { a.Save(); return false })
				return
			}
			a.Save() // what changed meanwhile
		})
	}()
}

// calls are those that tell the server what is different here.
func (y *spaceSync) calls(here map[string]project.Space, d project.Defaults) (out []server.Call) {
	for _, id := range slices.Sorted(maps.Keys(y.known)) {
		if _, ok := here[id]; !ok {
			out = append(out, server.Call{Do: "space-drop", Text: id})
		}
	}
	for _, id := range slices.Sorted(maps.Keys(here)) {
		s := here[id]
		known, ok := y.known[id]
		if !y.groups {
			s, known = s.Ungrouped(), known.Ungrouped()
		}
		if !ok || !known.Same(s) {
			s.Seq = known.Seq
			out = append(out, server.Call{Do: "space-put", Space: &s})
		}
	}
	if d != y.defaults {
		out = append(out, server.Call{Do: "space-defaults", Defaults: &d})
	}
	return out
}

// sent: the server has done a call.
func (y *spaceSync) sent(c server.Call, r *server.Reply) {
	switch c.Do {
	case "space-drop":
		delete(y.known, c.Text)
	case "space-put":
		if r.Spaces != nil {
			for _, s := range r.Spaces.Spaces {
				if s.Seq > y.known[s.ID].Seq {
					y.known[s.ID] = s
				}
			}
		}
	case "space-defaults":
		y.defaults = *c.Defaults
	}
}
