package ui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	glibv2 "github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"terminus/internal/project"
)

// Tabs can be in groups, as in a browser: next to each other after the group's name, which folds
// them. A group is there as long as a tab is in it.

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

// --- what the user does with them ------------------------------------------------------------

// toGroup puts the current tab into a group: "" makes a new one, "-" takes it out of its own.
func (w *Window) toGroup(id string) {
	t := w.tab()
	if t == nil {
		return
	}
	p := t.in()
	page := p.view.Page(t)
	switch id {
	case "-":
		p.ungroup(page)
	case "":
		p.ungroup(page) // from the edge of its old one, which stays together
		t.setGroup(w.newGroup())
		w.app.regroup()
		after(60, func() bool { p.editGroup(t.inGroup()); return false }) // for its name
	default:
		if g := w.app.group(id); g != nil && g != t.inGroup() {
			d := &tabDrag{from: p, pages: []*adw.TabPage{page}}
			for _, to := range w.layout.panes() {
				if last := to.lastOf(g); last >= 0 {
					d.land(to, last+1, g)
					return
				}
			}
		}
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

// fillGroups lists the groups that the current tab can go to.
func (w *Window) fillGroups(menu *gio.Menu) {
	menu.RemoveAll()
	add := func(name, id string) {
		item := gio.NewMenuItem(strings.ReplaceAll(name, "_", "__"), "")
		item.SetActionAndTargetValue("win.tab-to-group", glibv2.NewVariantString(id))
		menu.AppendItem(item)
	}
	now := groupOf(w.tab())
	for _, g := range w.groups() {
		if g != now {
			add(g.label(w), g.ID)
		}
	}
	add("New Group…", "")
	if now != nil {
		add("None", "-")
	}
}

// label is its name, or what it has if it has none.
func (g *tabGroup) label(w *Window) string {
	if g.Name != "" {
		return g.Name
	}
	n, first := 0, ""
	for _, t := range w.tabs() {
		if t.inGroup() == g {
			if n++; n == 1 {
				first = t.Label()
			}
		}
	}
	if n > 1 {
		return fmt.Sprintf("“%s” and %d more", first, n-1)
	}
	return "“" + first + "”"
}

// editGroup shows a group's name and colour, and what can be done with it.
func (p *pane) editGroup(g *tabGroup) {
	a := p.win.app
	i := slices.IndexFunc(p.bar.chips, func(c *groupChip) bool { return c.group == g })
	if p.gone || i < 0 {
		return
	}
	chip := p.bar.chips[i]
	pop := gtk.NewPopover()
	box := vbox(0, "split-menu")
	name := gtk.NewEntry()
	name.SetPlaceholderText("Name of the group")
	name.SetText(g.Name)
	name.SetMarginBottom(6)
	name.ConnectChanged(func() {
		g.Name = strings.TrimSpace(name.Text())
		a.regroup()
	})
	name.ConnectActivate(pop.Popdown)
	box.Append(name)
	colors := hbox(2, "group-colors")
	colors.SetHAlign(gtk.AlignCenter)
	var buttons []*gtk.Button
	for _, c := range project.GroupColors {
		dot := gtk.NewImageFromIconName("object-select-symbolic")
		dot.SetCSSClasses([]string{"group-dot", "g-" + c})
		b := gtk.NewButton()
		b.SetChild(dot)
		b.SetCSSClasses([]string{"flat", "circular"})
		setClass(b, "chosen", c == g.Color)
		b.SetTooltipText(strings.ToUpper(c[:1]) + c[1:])
		b.ConnectClicked(func() {
			g.Color = c
			for i, o := range buttons {
				setClass(o, "chosen", project.GroupColors[i] == c)
			}
			a.regroup()
		})
		buttons = append(buttons, b)
		colors.Append(b)
	}
	box.Append(colors)
	box.Append(separator())
	pages := func() (out []*adw.TabPage) {
		for _, t := range p.tabs() {
			if t.inGroup() == g {
				out = append(out, p.view.Page(t))
			}
		}
		return out
	}
	row := func(text string, f func()) { menuRow(pop, box, text, f) }
	row("New Session in Group", func() {
		if in := pages(); len(in) > 0 && !p.gone {
			p.win.activate(p)
			p.view.SetSelectedPage(in[len(in)-1]) // it opens next to it, in the same group
			p.win.newHere()
		}
	})
	row("Move Group to New Window", func() {
		d := &tabDrag{from: p, pages: pages(), group: g}
		if len(d.pages) > 0 {
			n := a.newWindow()
			d.land(n.firstPane(), 0, nil)
			n.Present()
		}
	})
	row("Ungroup", func() {
		for _, t := range p.tabs() {
			if t.inGroup() == g {
				t.setGroup(nil)
			}
		}
		a.regroup()
	})
	row("Close Group", func() { p.closeAll(pages()) })
	pop.SetChild(box)
	pop.SetHasArrow(false)
	pop.SetOffset(0, 8)
	pop.SetHAlign(gtk.AlignStart)
	// (Its parent is the bar, which stays when the group goes.)
	pop.SetParent(p.bar)
	if b, ok := chip.ComputeBounds(p.bar); ok {
		at := gdk.NewRectangle(int(b.X()), int(b.Y()), int(b.Width()), int(b.Height()))
		pop.SetPointingTo(&at)
	}
	pop.ConnectClosed(func() {
		idle(func() { pop.Unparent(); takeApart(pop) })
		p.refocus()
	})
	pop.Popup()
	name.GrabFocus()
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
