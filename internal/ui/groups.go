package ui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	glibv2 "github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"terminus/internal/project"
)

// Tabs can be in groups: the first one is the title, and the others stand beside it, until it is
// folded. A group is there as long as it has two tabs.

// tabGroup is one; its tabs share it.
type tabGroup struct{ project.Group }

// grouped is the part of a tab that knows its group.
type grouped struct{ group *tabGroup }

func (g *grouped) inGroup() *tabGroup   { return g.group }
func (g *grouped) setGroup(t *tabGroup) { g.group = t }
func (g *grouped) groupID() string {
	if g.group == nil {
		return ""
	}
	return g.group.ID
}

func groupOf(t tab) *tabGroup {
	if t == nil {
		return nil
	}
	return t.inGroup()
}

// paint gives a widget the group's colour.
func (g *tabGroup) paint(w gtk.Widgetter) {
	for _, c := range project.GroupColors {
		setClass(w, "g-"+c, c == g.Color)
	}
}

// group is the group with this ID, nil if there is none. Those of closed tabs are known until the
// app closes, so that a tab that opens again can be in its group.
func (a *App) group(id string) *tabGroup { return a.groups[id] }

// knowGroups takes in groups from the state file or the server.
func (a *App) knowGroups(groups []project.Group) {
	for _, g := range groups {
		if !slices.Contains(project.GroupColors, g.Color) { // from a newer version
			g.Color = project.GroupColors[0]
		}
		if have := a.groups[g.ID]; have != nil {
			have.Group = g
		} else {
			a.groups[g.ID] = &tabGroup{g}
		}
	}
}

// newGroup makes one, in the colour that the window uses least.
func (w *Window) newGroup() *tabGroup {
	used := map[string]int{}
	for _, g := range w.groups() {
		used[g.Color]++
	}
	color := project.GroupColors[0]
	for _, c := range project.GroupColors {
		if used[c] < used[color] {
			color = c
		}
	}
	g := &tabGroup{project.Group{ID: newKey(), Color: color}}
	w.app.groups[g.ID] = g
	return g
}

// groups are the window's.
func (w *Window) groups() []*tabGroup {
	var out []*tabGroup
	for _, t := range w.tabs() {
		if g := t.inGroup(); g != nil && !slices.Contains(out, g) {
			out = append(out, g)
		}
	}
	return out
}

// regroup shows a change of the groups.
func (a *App) regroup() {
	for _, w := range a.windows {
		for _, p := range w.layout.panes() {
			p.bar.later()
		}
	}
	a.Save()
}

func (a *App) fold(g *tabGroup, on bool) {
	g.Folded = on
	for _, w := range a.windows {
		for _, p := range w.layout.panes() {
			if pages := p.pagesOf(g); on && len(pages) > 0 && groupOf(p.tab()) == g {
				p.view.SetSelectedPage(pages[0]) // else the current one would stay beside it
			}
		}
	}
	a.regroup()
}

// gather keeps the tabs of each group together: after the first of them.
func (p *pane) gather() {
	var order []*tabGroup
	for _, t := range p.tabs() {
		order = append(order, t.inGroup())
	}
	if len(order) != p.view.NPages() {
		return
	}
	for {
		from, to := astray(order)
		if from < 0 {
			return
		}
		p.view.ReorderPage(p.view.NthPage(from), to)
		g := order[from]
		order = slices.Insert(slices.Delete(order, from, from+1), to, g)
	}
}

// astray is the first tab that is apart from its group, and where it belongs; -1: none is.
func astray(order []*tabGroup) (from, to int) {
	end := map[*tabGroup]int{}
	for i, g := range order {
		if g == nil {
			continue
		}
		if e, ok := end[g]; ok && e != i {
			return i, e
		}
		end[g] = i + 1
	}
	return -1, 0
}

// joinNext puts a tab without a group that came between two of the same group into it.
func (p *pane) joinNext(page *adw.TabPage) {
	a, at := p.win.app, p.view.PagePosition(page)
	if t := a.tab(page); t == nil || t.inGroup() != nil || at == 0 || at+1 >= p.view.NPages() {
		return
	} else if g := groupOf(a.tab(p.view.NthPage(at - 1))); g != nil && g == groupOf(a.tab(p.view.NthPage(at+1))) {
		t.setGroup(g)
	}
}

// dissolve ends the groups of which only one tab is left.
func (p *pane) dissolve() {
	count := map[*tabGroup]int{}
	for _, t := range p.tabs() {
		count[t.inGroup()]++
	}
	for _, t := range p.tabs() {
		if g := t.inGroup(); g != nil && count[g] == 1 {
			t.setGroup(nil)
			p.win.app.Save()
		}
	}
}

// --- what the user does with them ------------------------------------------------------------

// toGroup puts the current tab into the group of the tab with this key; the two become one if it
// has none. "" takes it out of its own.
func (w *Window) toGroup(key string) {
	t := w.tab()
	if t == nil {
		return
	}
	p := t.in()
	page := p.view.Page(t)
	if key == "" {
		p.ungroup(page)
		return
	}
	o := w.byKey(key)
	if o == nil || o == t {
		return
	}
	g := o.inGroup()
	if g == nil {
		g = w.newGroup()
		o.setGroup(g)
	}
	if to := o.in(); g != t.inGroup() {
		d := &tabDrag{from: p, pages: []*adw.TabPage{page}}
		d.land(to, to.lastOf(g)+1, g)
	}
}

// lastOf is the index of a group's last tab here, -1 without any.
func (p *pane) lastOf(g *tabGroup) int {
	last := -1
	for i, t := range p.tabs() {
		if t.inGroup() == g {
			last = i
		}
	}
	return last
}

// ungroup takes a tab out of its group: it goes after it, if it was not at the group's start.
func (p *pane) ungroup(page *adw.TabPage) {
	t := p.win.app.tab(page)
	g := groupOf(t)
	if g == nil {
		return
	}
	at, last := p.view.PagePosition(page), p.lastOf(g)
	t.setGroup(nil)
	if at > 0 && groupOf(p.win.app.tab(p.view.NthPage(at-1))) == g {
		p.view.ReorderPage(page, last)
	}
	p.win.app.regroup()
}

// move takes the current tab one place on: at a group's edge into it or out of it, and past a
// folded one.
func (p *pane) move(by int) {
	page := p.view.SelectedPage()
	if page == nil {
		return
	}
	a := p.win.app
	t, at := a.tab(page), p.view.PagePosition(page)
	g, to := groupOf(t), at+by
	if pages := p.pagesOf(g); g != nil && g.Folded && p.view.PagePosition(pages[0]) == at { // all of it goes
		to = at - 1
		if by > 0 {
			to = at + len(pages)
		}
		if to < 0 || to >= p.view.NPages() {
			return
		}
		if next := groupOf(a.tab(p.view.NthPage(to))); next != nil {
			if to = p.lastOf(next); by < 0 {
				to -= len(p.pagesOf(next)) - 1
			}
		}
		if by > 0 {
			to++
		}
		(&tabDrag{from: p, pages: pages, group: g}).land(p, to, nil)
		return
	}
	next := (*tabGroup)(nil)
	if to >= 0 && to < p.view.NPages() {
		next = groupOf(a.tab(p.view.NthPage(to)))
	}
	switch {
	case g != next && g != nil: // out
		t.setGroup(nil)
	case g != next && next.Folded: // past it
		for to+by >= 0 && to+by < p.view.NPages() && groupOf(a.tab(p.view.NthPage(to+by))) == next {
			to += by
		}
		p.view.ReorderPage(page, to)
	case g != next: // in
		t.setGroup(next)
	case to >= 0 && to < p.view.NPages():
		p.view.ReorderPage(page, to)
	}
	a.regroup()
}

// open are the pages whose tabs show: those of a folded group don't, but for the current one.
func (p *pane) open() []*adw.TabPage {
	var out []*adw.TabPage
	for i := range p.view.NPages() {
		page := p.view.NthPage(i)
		if g := groupOf(p.win.app.tab(page)); g == nil || !g.Folded || page.Selected() {
			out = append(out, page)
		}
	}
	return out
}

// step goes to the next or previous tab, around the ends.
func (p *pane) step(by int) {
	pages := p.open()
	i := slices.IndexFunc(pages, (*adw.TabPage).Selected)
	if n := len(pages); i >= 0 && n > 1 {
		p.view.SetSelectedPage(pages[(i+by+n)%n])
	}
}

// addGroupMenu adds what the current tab's menu has about groups: those it can go in, which are
// the first tabs of groups and the tabs in none, and what its own group can do.
func (w *Window) addGroupMenu(menu *gio.Menu) {
	item := func(menu *gio.Menu, name, action, value string) {
		i := gio.NewMenuItem(strings.ReplaceAll(name, "_", "__"), "")
		i.SetActionAndTargetValue(action, glibv2.NewVariantString(value))
		menu.AppendItem(i)
	}
	t := w.tab()
	now := groupOf(t)
	with := gio.NewMenu()
	seen := map[*tabGroup]bool{now: now != nil}
	for _, o := range w.tabs() {
		g := o.inGroup()
		if o == t || seen[g] {
			continue
		}
		if g != nil {
			seen[g] = true
		}
		item(with, short(o.Label(), 50), "win.tab-to-group", o.state().Key)
	}
	if now == nil {
		if with.NItems() > 0 {
			menu.AppendSubmenu("Group With", with)
		}
		return
	}
	fold := "Fold"
	if now.Folded {
		fold = "Unfold"
	}
	colors := gio.NewMenu()
	for _, c := range project.GroupColors {
		name := strings.ToUpper(c[:1]) + c[1:]
		if c == now.Color {
			name += " ✓"
		}
		item(colors, name, "win.group-color", c)
	}
	look := menuOf(fold, "win.fold-group")
	look.AppendSubmenu("Color", colors)
	tab := menuOf("Take This Tab Out", "win.leave-group")
	if pages := t.in().pagesOf(now); len(pages) > 0 && w.app.tab(pages[0]) != t {
		tab.Append("Make This Tab the First", "win.first-in-group")
	}
	if with.NItems() > 0 {
		tab.AppendSubmenu("Group With", with)
	}
	group := gio.NewMenu()
	group.AppendSection("", look)
	group.AppendSection("", tab)
	group.AppendSection("", menuOf("Move Group to New Window", "win.group-to-window", "Ungroup", "win.ungroup", "Close Group", "win.close-group"))
	menu.AppendSubmenu("Group", group)
}

// pagesOf are the pages of a group here, in order.
func (p *pane) pagesOf(g *tabGroup) (out []*adw.TabPage) {
	for _, t := range p.tabs() {
		if g != nil && t.inGroup() == g {
			out = append(out, p.view.Page(t))
		}
	}
	return out
}

// groupActions are for the group of the current tab.
func (w *Window) groupActions(add func(name string, f func())) {
	with := func(name string, f func(p *pane, g *tabGroup, pages []*adw.TabPage)) {
		add(name, func() {
			if t := w.tab(); groupOf(t) != nil {
				f(t.in(), t.inGroup(), t.in().pagesOf(t.inGroup()))
			}
		})
	}
	a := w.app
	with("fold-group", func(_ *pane, g *tabGroup, _ []*adw.TabPage) { a.fold(g, !g.Folded) })
	with("leave-group", func(p *pane, _ *tabGroup, _ []*adw.TabPage) { p.ungroup(p.view.SelectedPage()) })
	with("first-in-group", func(p *pane, _ *tabGroup, pages []*adw.TabPage) {
		p.view.ReorderPage(p.view.SelectedPage(), p.view.PagePosition(pages[0]))
	})
	with("group-to-window", func(p *pane, g *tabGroup, pages []*adw.TabPage) {
		n := a.newWindow()
		(&tabDrag{from: p, pages: pages, group: g}).land(n.firstPane(), 0, nil)
		n.Present()
	})
	with("ungroup", func(p *pane, _ *tabGroup, pages []*adw.TabPage) {
		for _, page := range pages {
			a.tab(page).setGroup(nil)
		}
		a.regroup()
	})
	with("close-group", func(p *pane, _ *tabGroup, pages []*adw.TabPage) { p.closeAll(pages) })
	color := gio.NewSimpleAction("group-color", glibv2.NewVariantType("s"))
	color.ConnectActivate(func(v *glibv2.Variant) {
		if g := groupOf(w.tab()); g != nil {
			g.Color = v.String()
			a.regroup()
		}
	})
	w.AddAction(color)
}

// closeAll closes tabs, after one question if some of them still work.
func (p *pane) closeAll(pages []*adw.TabPage) {
	busy := 0
	for _, page := range pages {
		if c := p.win.app.conversation(page); c != nil && c.Working() && c.computer == nil {
			busy++
		}
	}
	shut := func(yes bool) {
		if !yes {
			return
		}
		y := &p.win.app.sync
		was := y.quiet
		y.quiet = true // asked already
		for _, page := range pages {
			if t := p.win.app.tab(page); t != nil && t.in() == p {
				p.view.ClosePage(page)
			}
		}
		y.quiet = was
	}
	if busy == 0 {
		shut(true)
		return
	}
	what := "A session in it is"
	if busy > 1 {
		what = fmt.Sprintf("%d sessions in it are", busy)
	}
	p.win.confirm("Close this group?", what+" still working. You can open the sessions again later.", shut)
}
