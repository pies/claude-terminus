package ui

import (
	"math"
	"slices"
	"strings"

	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	glibv2 "github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"terminus/internal/claude"
)

// node is a place in a window's layout: a pane, or two places side by side or one above the
// other.
type node struct {
	parent *node
	pane   *pane
	paned  *gtk.Paned
	a, b   *node
	ratio  float64 // until the paned has a size, which its position needs
}

func (n *node) widget() gtk.Widgetter {
	if n.pane != nil {
		return n.pane
	}
	return n.paned
}

func (n *node) panes() []*pane {
	if n == nil {
		return nil
	}
	if n.pane != nil {
		return []*pane{n.pane}
	}
	return append(n.a.panes(), n.b.panes()...)
}

// find is the node of a pane.
func (n *node) find(p *pane) *node {
	switch {
	case n == nil || n.pane == p:
		return n
	case n.pane != nil:
		return nil
	}
	if at := n.a.find(p); at != nil {
		return at
	}
	return n.b.find(p)
}

// put shows a widget (or nothing) in a node's place.
func (w *Window) put(n *node, child gtk.Widgetter) {
	if n.parent != nil && n.parent.paned.FocusChild() != nil {
		w.Window.SetFocus(nil) // else GTK warns about a focus that is gone
	}
	switch {
	case n.parent == nil:
		w.root.SetChild(child)
	case n.parent.a == n:
		n.parent.paned.SetStartChild(child)
	default:
		n.parent.paned.SetEndChild(child)
	}
}

// join makes n the parent of a and b, which are in no place yet.
func (w *Window) join(n, a, b *node, o gtk.Orientation, ratio float64) {
	p := gtk.NewPaned(o)
	p.SetWideHandle(true)
	p.SetShrinkStartChild(false)
	p.SetShrinkEndChild(false)
	n.pane, n.paned, n.a, n.b, n.ratio = nil, p, a, b, ratio
	a.parent, b.parent = n, n
	p.SetStartChild(a.widget())
	p.SetEndChild(b.widget())
	var first glib.SignalHandle
	first = p.NotifyProperty("max-position", func() {
		if size := panedSize(p); size > 0 && n.ratio > 0 {
			p.SetPosition(int(math.Round(float64(size) * n.ratio)))
			n.ratio = 0
			p.HandlerDisconnect(first)
		}
	})
	p.NotifyProperty("position", w.app.Save)
}

// panedSize is the size the two sides share, 0 before the first layout. (Not max-position,
// which leaves out what the second side needs at least.)
func panedSize(p *gtk.Paned) int {
	if p.Orientation() == gtk.OrientationVertical {
		return p.Height()
	}
	return p.Width()
}

// share is how much of a split its first side has.
func (n *node) share() float64 {
	if n.ratio > 0 {
		return n.ratio
	}
	if size := panedSize(n.paned); size > 0 {
		return math.Round(1000*float64(n.paned.Position())/float64(size)) / 1000
	}
	return 0.5
}

// split makes a new pane next to one: right of it or below it, or before it.
func (w *Window) split(p *pane, o gtk.Orientation, before bool) *pane {
	n, made := w.layout.find(p), w.newPane()
	w.put(n, nil)
	a, b := &node{pane: p}, &node{pane: made}
	if before {
		a, b = b, a
	}
	w.join(n, a, b, o, 0.5)
	w.put(n, n.widget())
	w.mark()
	return made
}

// firstPane is for a window without any.
func (w *Window) firstPane() *pane {
	if w.active == nil {
		w.active = w.newPane()
		w.layout = &node{pane: w.active}
		w.put(w.layout, w.active)
		w.stack.SetVisibleChildName("tabs")
		w.mark()
	}
	return w.active
}

// remove takes an empty pane out; its neighbour gets the place.
func (w *Window) remove(p *pane) {
	n := w.layout.find(p)
	if n == nil {
		return
	}
	p.gone = true
	up := n.parent
	if up == nil {
		w.put(n, nil)
		w.layout, w.active = nil, nil
		w.stack.SetVisibleChildName("empty")
		w.showTitle()
		w.app.Save()
		return
	}
	rest := up.a
	if rest == n {
		rest = up.b
	}
	next := w.active
	if next == p {
		next = rest.panes()[0]
	}
	w.put(up.a, nil)
	w.put(up.b, nil)
	up.pane, up.paned, up.a, up.b, up.ratio = rest.pane, rest.paned, rest.a, rest.b, rest.ratio
	if up.paned != nil {
		up.a.parent, up.b.parent = up, up
	}
	w.put(up, up.widget())
	w.activate(next)
	next.focus()
	w.app.Save()
}

// neighbour is the pane next to the active one in a direction, as they are on the screen.
func (w *Window) neighbour(dx, dy float64) *pane {
	type point struct{ x, y float64 }
	centre := func(p *pane) (point, bool) {
		b, ok := p.ComputeBounds(w.root)
		if !ok {
			return point{}, false
		}
		return point{float64(b.X() + b.Width()/2), float64(b.Y() + b.Height()/2)}, true
	}
	if w.active == nil {
		return nil
	}
	from, ok := centre(w.active)
	if !ok {
		return nil
	}
	var best *pane
	least := math.Inf(1)
	for _, p := range w.layout.panes() {
		at, ok := centre(p)
		ahead := (at.x-from.x)*dx + (at.y-from.y)*dy
		if p == w.active || !ok || ahead <= 0 {
			continue
		}
		if score := ahead + 2*math.Abs((at.x-from.x)*dy+(at.y-from.y)*dx); score < least {
			best, least = p, score
		}
	}
	return best
}

// swap changes the places of the active pane and the one next to it.
func (w *Window) swap(dx, dy float64) {
	p, other := w.active, w.neighbour(dx, dy)
	if other == nil {
		return
	}
	a, b := w.layout.find(p), w.layout.find(other)
	w.put(a, nil)
	w.put(b, nil)
	a.pane, b.pane = other, p
	w.put(a, other)
	w.put(b, p)
	w.activate(p)
	p.focus()
	w.app.Save()
}

// unsplit moves a pane's tabs to its neighbour, which closes the pane.
func (w *Window) unsplit(p *pane) {
	n := w.layout.find(p)
	if n == nil || n.parent == nil {
		return
	}
	rest := n.parent.a
	if rest == n {
		rest = n.parent.b
	}
	to, shown := rest.panes()[0], p.view.SelectedPage()
	for p.view.NPages() > 0 {
		p.view.TransferPage(p.view.NthPage(0), to.view, to.view.NPages())
	}
	if shown != nil {
		to.view.SetSelectedPage(shown)
	}
	w.activate(to)
	to.focus()
}

// moveTab moves the current tab to another pane.
func (w *Window) moveTab(to *pane) {
	from := w.active
	page := from.view.SelectedPage()
	if to == from {
		return
	}
	w.app.tab(page).setGroup(nil) // that stays here
	from.view.TransferPage(page, to.view, to.view.NPages())
	to.view.SetSelectedPage(page)
	to.win.activate(to)
	to.focus()
}

// fillWindows lists the other windows for the current tab, and a new one.
func (w *Window) fillWindows(menu *gio.Menu) {
	menu.RemoveAll()
	for _, o := range w.app.windows {
		if o != w {
			name := o.Title()
			if o.project != nil {
				name = o.project.Label()
			}
			item := gio.NewMenuItem(strings.ReplaceAll(name, "_", "__"), "")
			item.SetActionAndTargetValue("win.tab-to-window", glibv2.NewVariantString(o.id))
			menu.AppendItem(item)
		}
	}
	item := gio.NewMenuItem("New Window", "")
	item.SetActionAndTargetValue("win.tab-to-window", glibv2.NewVariantString(""))
	menu.AppendItem(item)
}

// tabToWindow moves the current tab to the window with this id, or to a new one.
func (w *Window) tabToWindow(id string) {
	if w.tab() == nil {
		return
	}
	i := slices.IndexFunc(w.app.windows, func(o *Window) bool { return o.id == id })
	to := (*Window)(nil)
	switch {
	case i >= 0:
		to = w.app.windows[i]
	case id == "":
		to = w.app.newWindow()
	default:
		return // closed since the menu was opened
	}
	w.moveTab(to.firstPane())
	to.Present()
}

// tabToOther moves the current tab to the next pane; to a new one on the right if there is
// only one.
func (w *Window) tabToOther() {
	panes := w.layout.panes()
	switch {
	case w.tab() == nil:
	case len(panes) > 1:
		w.moveTab(panes[(slices.Index(panes, w.active)+1)%len(panes)])
	case w.active.view.NPages() > 1:
		w.moveTab(w.split(w.active, gtk.OrientationHorizontal, false))
	}
}

// sendTab moves the current tab to the pane right or below (1), or left or above (-1). With
// none there, it makes one.
func (w *Window) sendTab(step float64) {
	if w.tab() == nil {
		return
	}
	to := w.neighbour(step, 0)
	if to == nil {
		to = w.neighbour(0, step)
	}
	if to == nil {
		if w.active.view.NPages() < 2 {
			return
		}
		to = w.split(w.active, gtk.OrientationHorizontal, step < 0)
	}
	w.moveTab(to)
}

// --- state -----------------------------------------------------------------------------

// layoutState is a node: a split with its two sides, or a pane with its tabs.
type layoutState struct {
	Split    string         `json:"split,omitempty"` // "h": side by side, "v": one above the other
	Ratio    float64        `json:"ratio,omitempty"`
	Sides    []*layoutState `json:"sides,omitempty"`
	Tabs     []tabState     `json:"tabs,omitempty"`
	Selected int            `json:"selected,omitempty"`
	Active   bool           `json:"active,omitempty"`
}

func (n *node) state(active *pane) *layoutState {
	if n == nil {
		return nil
	}
	if n.pane == nil {
		st := &layoutState{Split: "h", Ratio: n.share(), Sides: []*layoutState{n.a.state(active), n.b.state(active)}}
		if n.paned.Orientation() == gtk.OrientationVertical {
			st.Split = "v"
		}
		return st
	}
	st := &layoutState{Active: n.pane == active}
	current := n.pane.tab()
	for _, t := range n.pane.tabs() {
		if t == current {
			st.Selected = len(st.Tabs)
		}
		st.Tabs = append(st.Tabs, t.state())
	}
	return st
}

// tabs is the number of tabs in it.
func (st *layoutState) tabs() int { return len(st.all()) }

// all are its tabs.
func (st *layoutState) all() []tabState {
	if st == nil {
		return nil
	}
	out := slices.Clone(st.Tabs)
	for _, s := range st.Sides {
		out = append(out, s.all()...)
	}
	return out
}

// folders are those of its tabs, each once.
func (st *layoutState) folders() []string {
	var out []string
	for _, t := range st.all() {
		out = append(out, claude.ShortPath(t.Cwd))
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// build makes the layout anew, without the panes that had no tabs.
func (w *Window) build(st *layoutState) *node {
	if st.tabs() == 0 {
		return nil
	}
	if len(st.Sides) == 2 {
		a, b := w.build(st.Sides[0]), w.build(st.Sides[1])
		if a == nil {
			return b
		}
		if b == nil {
			return a
		}
		o := gtk.OrientationHorizontal
		if st.Split == "v" {
			o = gtk.OrientationVertical
		}
		n := &node{}
		w.join(n, a, b, o, min(0.95, max(0.05, st.Ratio)))
		return n
	}
	p := w.newPane()
	for _, t := range st.Tabs {
		p.restore(t)
	}
	if p.view.NPages() == 0 { // its tabs didn't come back (a To Do tab opens the sidebar now)
		p.gone = true
		return nil
	}
	if st.Selected >= 0 && st.Selected < p.view.NPages() {
		p.view.SetSelectedPage(p.view.NthPage(st.Selected))
	}
	if st.Active || w.active == nil {
		w.active = p
	}
	return &node{pane: p}
}
