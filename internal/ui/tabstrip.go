package ui

import (
	"math"
	"slices"
	"strconv"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"
)

// tabStrip is the tab bar of a pane. libadwaita's has no groups, and cannot hide a tab; its
// TabView, which has the pages, is used as it is.
type tabStrip struct {
	*gtk.Box
	p      *pane
	scroll *gtk.ScrolledWindow
	row    *gtk.Box // the tabs, each group's name before its tabs
	tabs   []*stripTab
	chips  []*groupChip
	due    bool // sync runs soon
	show   bool // and scrolls to the selected tab
	marked gtk.Widgetter
	hover  *stripTab // something that is dragged is over it
}

// stripTab is a tab in it.
type stripTab struct {
	*gtk.Box
	page   *adw.TabPage
	icon   *gtk.Image
	busy   *adw.Spinner
	title  *gtk.Label
	group  *tabGroup
	follow []glib.SignalHandle // of the page
}

// groupChip is a group's name in it.
type groupChip struct {
	*gtk.Box
	group *tabGroup
	name  *gtk.Label
	count *gtk.Label
	icon  *gtk.Image
	busy  *adw.Spinner
}

func newTabStrip(p *pane, end gtk.Widgetter) *tabStrip {
	s := &tabStrip{Box: hbox(0, "tab-strip"), p: p, scroll: gtk.NewScrolledWindow(), row: hbox(4, "strip-row")}
	s.scroll.SetPolicy(gtk.PolicyExternal, gtk.PolicyNever)
	s.scroll.SetHExpand(true)
	s.scroll.SetChild(s.row)
	s.Append(s.scroll)
	gtk.BaseWidget(end).SetVAlign(gtk.AlignCenter)
	gtk.BaseWidget(end).AddCSSClass("strip-end")
	s.Append(end)

	click := gtk.NewGestureClick()
	click.SetButton(0)
	click.ConnectPressed(func(_ int, x, _ float64) {
		t, g := s.at(x)
		switch button := click.CurrentButton(); {
		case t != nil && button == gdk.BUTTON_PRIMARY:
			p.view.SetSelectedPage(t.page)
			idle(p.focus)
		case t != nil && button == gdk.BUTTON_SECONDARY:
			p.tabMenu(t, x)
		case g != nil && button == gdk.BUTTON_SECONDARY:
			p.editGroup(g.group)
		}
	})
	click.ConnectReleased(func(_ int, x, _ float64) { // (not after a drag)
		t, g := s.at(x)
		switch button := click.CurrentButton(); {
		case t != nil && button == gdk.BUTTON_MIDDLE:
			p.view.ClosePage(t.page)
		case g != nil && button == gdk.BUTTON_PRIMARY:
			p.win.app.fold(g.group, !g.group.Folded)
		}
	})
	control(s.row, click)

	// The wheel moves it sideways.
	wheel := gtk.NewEventControllerScroll(gtk.EventControllerScrollBothAxes)
	wheel.SetPropagationPhase(gtk.PhaseCapture)
	wheel.ConnectScroll(func(dx, dy float64) bool {
		a := s.scroll.HAdjustment()
		if a.Upper() <= a.PageSize() {
			return false
		}
		if wheel.Unit() == gdk.ScrollUnitWheel {
			dx, dy = 60*dx, 60*dy
		}
		a.SetValue(a.Value() + dx + dy)
		return true
	})
	control(s.scroll, wheel)
	s.drags()
	return s
}

// later brings it up to date once what happens now is over.
func (s *tabStrip) later() {
	if s.due {
		return
	}
	s.due = true
	idle(func() {
		s.due = false
		if !s.p.gone {
			s.sync()
		}
	})
}

// sync makes it show the pages as they are.
func (s *tabStrip) sync() {
	p := s.p
	p.gather()
	var pages []*adw.TabPage
	for i := range p.view.NPages() {
		pages = append(pages, p.view.NthPage(i))
	}
	s.tabs = slices.DeleteFunc(s.tabs, func(t *stripTab) bool {
		if slices.ContainsFunc(pages, t.is) {
			return false
		}
		s.drop(t)
		return true
	})
	var prev gtk.Widgetter
	place := func(w gtk.Widgetter) {
		if gtk.BaseWidget(w).Parent() == nil {
			s.row.InsertChildAfter(w, prev)
		} else {
			s.row.ReorderChildAfter(w, prev)
		}
		prev = w
	}
	var tabs []*stripTab
	var chips []*groupChip
	for _, page := range pages {
		i := slices.IndexFunc(s.tabs, func(t *stripTab) bool { return t.is(page) })
		var t *stripTab
		if i >= 0 {
			t = s.tabs[i]
		} else {
			t = s.newTab(page)
		}
		g := groupOf(p.win.app.tab(page))
		if t.group != g {
			if t.group != nil {
				t.RemoveCSSClass("g-" + t.group.Color)
			}
			t.group = g
		}
		if g != nil && !slices.ContainsFunc(chips, func(c *groupChip) bool { return c.group == g }) {
			j := slices.IndexFunc(s.chips, func(c *groupChip) bool { return c.group == g })
			if j < 0 {
				s.chips = append(s.chips, newGroupChip(g))
				j = len(s.chips) - 1
			}
			chips = append(chips, s.chips[j])
			place(s.chips[j])
		}
		place(t)
		tabs = append(tabs, t)
		t.refresh()
	}
	for _, c := range s.chips {
		if !slices.Contains(chips, c) {
			s.row.Remove(c)
			takeApart(c)
		}
	}
	s.tabs, s.chips = tabs, chips
	for _, c := range chips {
		c.refresh(s.in(c.group))
	}
	if s.show {
		s.show = false
		after(30, func() bool { s.reveal(); return false }) // once it has its place
	}
}

func (t *stripTab) is(page *adw.TabPage) bool {
	return glib.InternObject(t.page).Native() == glib.InternObject(page).Native()
}

func (s *tabStrip) in(g *tabGroup) []*stripTab {
	var out []*stripTab
	for _, t := range s.tabs {
		if t.group == g {
			out = append(out, t)
		}
	}
	return out
}

func (s *tabStrip) newTab(page *adw.TabPage) *stripTab {
	t := &stripTab{Box: hbox(6, "strip-tab"), page: page, icon: gtk.NewImage(), busy: adw.NewSpinner(), title: label("")}
	t.SetHExpand(true)
	t.SetSizeRequest(120, -1)
	t.title.SetEllipsize(pango.EllipsizeEnd)
	t.title.SetMaxWidthChars(1) // all tabs are as wide, whatever their titles
	t.title.SetHExpand(true)
	t.Append(t.busy)
	t.Append(t.icon)
	t.Append(t.title)
	shut := gtk.NewButtonFromIconName("window-close-symbolic")
	shut.SetCSSClasses([]string{"flat", "circular", "strip-close"})
	shut.SetVAlign(gtk.AlignCenter)
	shut.SetFocusOnClick(false)
	shut.SetTooltipText("Close Tab")
	shut.ConnectClicked(func() { s.p.view.ClosePage(t.page) })
	t.Append(shut)
	for _, name := range []string{"title", "tooltip", "icon", "loading", "needs-attention"} {
		t.follow = append(t.follow, page.NotifyProperty(name, func() { s.later() }))
	}
	return t
}

func (s *tabStrip) drop(t *stripTab) {
	for _, h := range t.follow {
		t.page.HandlerDisconnect(h)
	}
	if s.hover == t {
		s.hover = nil
	}
	s.row.Remove(t)
	takeApart(t)
}

func (t *stripTab) refresh() {
	page, on := t.page, t.page.Selected()
	if title := page.Title(); title != t.title.Text() {
		t.title.SetText(title)
	}
	t.title.SetTooltipText(page.Tooltip())
	t.busy.SetVisible(page.Loading())
	icon := page.Icon()
	if icon != nil {
		t.icon.SetFromGIcon(icon)
	}
	t.icon.SetVisible(icon != nil && !page.Loading())
	setClass(t, "selected", on)
	setClass(t, "attention", page.NeedsAttention())
	setClass(t, "grouped", t.group != nil)
	if t.group != nil {
		t.group.paint(t)
	}
	t.SetVisible(on || t.group == nil || !t.group.Folded) // the one that shows always has its tab
}

func newGroupChip(g *tabGroup) *groupChip {
	c := &groupChip{Box: hbox(5, "strip-group"), group: g, name: label(""), count: label("", "strip-count"), icon: gtk.NewImage(), busy: adw.NewSpinner()}
	c.SetVAlign(gtk.AlignCenter)
	c.Append(c.busy)
	c.Append(c.icon)
	c.Append(c.name)
	c.Append(c.count)
	return c
}

// refresh shows its name; when folded also how many tabs it has, and what they are at.
func (c *groupChip) refresh(tabs []*stripTab) {
	g := c.group
	c.name.SetText(short(g.Name, 24)) // (not by GTK, which would cut it to "…" before any tab)
	c.name.SetVisible(g.Name != "")
	g.paint(c)
	setClass(c, "folded", g.Folded)
	setClass(c, "unnamed", g.Name == "" && !g.Folded)
	c.count.SetVisible(g.Folded)
	c.count.SetText(strconv.Itoa(len(tabs)))
	waits, news, busy := false, false, false
	for _, t := range tabs {
		if t.page.Selected() {
			continue // it has its tab
		}
		if s, ok := theApp.tab(t.page).(*Conversation); ok {
			waits = waits || s.S.State() == "waiting"
		}
		news = news || t.page.NeedsAttention()
		busy = busy || t.page.Loading()
	}
	c.icon.SetFromIconName("dialog-question-symbolic")
	c.icon.SetVisible(g.Folded && waits)
	c.busy.SetVisible(g.Folded && busy && !waits)
	setClass(c, "attention", g.Folded && news)
	tip := "Fold this group"
	if g.Folded {
		tip = "Unfold this group"
	}
	c.SetTooltipText(tip + "; right-click to change it")
}

// reveal scrolls to the selected tab.
func (s *tabStrip) reveal() {
	for _, t := range s.tabs {
		if !s.p.gone && t.page.Selected() {
			if b, ok := t.ComputeBounds(s.row); ok {
				s.scroll.HAdjustment().ClampPage(float64(b.X()), float64(b.X()+b.Width()))
			}
		}
	}
}

// at is the tab, or the group's name, at this place in the row.
func (s *tabStrip) at(x float64) (*stripTab, *groupChip) {
	for _, it := range s.items() {
		if x >= it.from && x < it.to {
			if it.chip {
				return nil, it.of
			}
			return s.tabs[it.index], nil
		}
	}
	return nil, nil
}

// --- where something is dropped --------------------------------------------------------------

// stripItem is what shows in the row: a tab, or a group's name.
type stripItem struct {
	from, to float64
	chip     bool
	of       *groupChip // the group it is, or is in; nil: none
	index    int        // of the tab; of the group's first one
	first    int        // the group's first tab, and the one after its last
	past     int
	folded   bool
	last     bool // nothing of its group comes after it
}

func (s *tabStrip) items() []stripItem {
	var out []stripItem
	add := func(w gtk.Widgetter, it stripItem) {
		if b, ok := gtk.BaseWidget(w).ComputeBounds(s.row); ok && gtk.BaseWidget(w).Visible() {
			it.from, it.to = float64(b.X()), float64(b.X()+b.Width())
			if n := len(out); n > 0 && out[n-1].of != nil && out[n-1].of != it.of {
				out[n-1].last = true
			}
			out = append(out, it)
		}
	}
	var chip *groupChip
	var span stripItem
	for i, t := range s.tabs {
		if t.group == nil {
			chip = nil
			add(t, stripItem{index: i})
			continue
		}
		if chip == nil || chip.group != t.group {
			j := slices.IndexFunc(s.chips, func(c *groupChip) bool { return c.group == t.group })
			if j < 0 {
				continue
			}
			chip = s.chips[j]
			span = stripItem{of: chip, first: i, past: i + len(s.in(t.group)), folded: t.group.Folded}
			it := span
			it.chip, it.index = true, i
			add(chip, it)
		}
		it := span
		it.index = i
		add(t, it)
	}
	if n := len(out); n > 0 && out[n-1].of != nil {
		out[n-1].last = true
	}
	return out
}

// tabSpot is where tabs would go: before the one with this index, into this group.
type tabSpot struct {
	index int
	into  *groupChip // nil: in no group
	on    int        // the item that shows it
	side  string     // and where: "before", "after", or "into" it
}

// dropSpot is the place for a dragged tab, or a whole group, at x. Near the end of a group is a
// place in it and, at the very end, one after it.
func dropSpot(items []stripItem, x float64, whole bool) tabSpot {
	if len(items) == 0 {
		return tabSpot{on: -1}
	}
	on := len(items) - 1
	for i, it := range items {
		if x < it.to {
			on = i
			break
		}
	}
	it := items[on]
	part := (x - it.from) / max(1, it.to-it.from) // 0 to 1
	if it.of == nil {
		if part < 0.5 {
			return tabSpot{it.index, nil, on, "before"}
		}
		return tabSpot{it.index + 1, nil, on, "after"}
	}
	if whole { // never into another group: before it or after it
		a, b := on, on
		for a > 0 && items[a-1].of == it.of {
			a--
		}
		for b < len(items)-1 && items[b+1].of == it.of {
			b++
		}
		if x < (items[a].from+items[b].to)/2 {
			return tabSpot{it.first, nil, a, "before"}
		}
		return tabSpot{it.past, nil, b, "after"}
	}
	switch {
	case it.chip && it.folded:
		if part < 0.25 {
			return tabSpot{it.first, nil, on, "before"}
		}
		if part > 0.75 && it.last {
			return tabSpot{it.past, nil, on, "after"}
		}
		return tabSpot{it.past, it.of, on, "into"}
	case it.chip:
		if part < 0.5 {
			return tabSpot{it.first, nil, on, "before"}
		}
		return tabSpot{it.first, it.of, on, "after"}
	case part < 0.5:
		return tabSpot{it.index, it.of, on, "before"}
	case it.last && part > 0.75:
		return tabSpot{it.past, nil, on, "after"}
	}
	return tabSpot{it.index + 1, it.of, on, "after"}
}

// mark shows where a tab would go; nil: nowhere.
func (s *tabStrip) mark(at *tabSpot, items []stripItem) {
	if s.marked != nil {
		for _, class := range []string{"drop-before", "drop-after", "drop-into", "drop-in-group"} {
			gtk.BaseWidget(s.marked).RemoveCSSClass(class)
		}
		s.marked = nil
	}
	if at == nil || at.on < 0 {
		return
	}
	if it := items[at.on]; it.chip {
		s.marked = it.of
	} else {
		s.marked = s.tabs[it.index]
	}
	gtk.BaseWidget(s.marked).AddCSSClass("drop-" + at.side)
	setClass(s.marked, "drop-in-group", at.into != nil)
}

// drags lets tabs and groups be dragged from it and dropped on it, and a task on a tab.
func (s *tabStrip) drags() {
	p, a := s.p, s.p.win.app
	s.row.AddController(s.dragSource())

	drop := gtk.NewDropTarget(adw.GTypeTabView, gdk.ActionMove)
	drop.ConnectAccept(func(gdk.Dropper) bool { return a.carried != nil })
	aim := func(x float64) (tabSpot, []stripItem) {
		x += s.scroll.HAdjustment().Value()
		items := s.items()
		return dropSpot(items, x, a.carried.group != nil), items
	}
	over := func(x, _ float64) gdk.DragAction {
		if a.carried == nil {
			return 0
		}
		s.nudge(x)
		at, items := aim(x)
		s.mark(&at, items)
		return gdk.ActionMove
	}
	drop.ConnectEnter(over)
	drop.ConnectMotion(over)
	drop.ConnectLeave(func() { s.mark(nil, nil) })
	drop.ConnectDrop(func(_ *glib.Value, x, _ float64) bool {
		if a.carried == nil {
			return false
		}
		at, _ := aim(x)
		s.mark(nil, nil)
		var into *tabGroup
		if at.into != nil {
			into = at.into.group
		}
		d := a.carried
		a.landed = func() { d.land(p, at.index, into) }
		return true
	})
	control(s.scroll, drop)

	task := gtk.NewDropTarget(glib.TypeString, gdk.ActionCopy)
	under := func(x float64) *Conversation {
		t, _ := s.at(x + s.scroll.HAdjustment().Value())
		if t == nil {
			return nil
		}
		return a.conversation(t.page)
	}
	task.ConnectAccept(func(gdk.Dropper) bool { return a.dragged != nil })
	can := func(x, _ float64) gdk.DragAction {
		if a.dragged == nil || under(x) == nil {
			return 0
		}
		return gdk.ActionCopy
	}
	task.ConnectEnter(can)
	task.ConnectMotion(can)
	task.ConnectDrop(func(_ *glib.Value, x, _ float64) bool {
		c := under(x)
		return c != nil && c.work(a.dragged)
	})
	control(s.scroll, task)

	// A file, or a task, that stays over a tab shows it, to be dropped in it.
	wait := gtk.NewDropControllerMotion()
	hover := func(x, _ float64) {
		t, _ := s.at(x + s.scroll.HAdjustment().Value())
		if a.carried != nil || t == s.hover {
			return
		}
		if s.hover = t; t != nil {
			after(600, func() bool {
				if s.hover == t && !p.gone {
					p.view.SetSelectedPage(t.page)
				}
				return false
			})
		}
	}
	wait.ConnectEnter(hover)
	wait.ConnectMotion(hover)
	wait.ConnectLeave(func() { s.hover = nil })
	control(s.scroll, wait)
}

// nudge scrolls it when something is dragged to one of its ends.
func (s *tabStrip) nudge(x float64) {
	a := s.scroll.HAdjustment()
	switch {
	case x < 24:
		a.SetValue(a.Value() - 12)
	case x > float64(s.scroll.Width())-24:
		a.SetValue(a.Value() + 12)
	}
}

// dragSource drags the tab, or the group, that the pointer is on.
func (s *tabStrip) dragSource() *gtk.DragSource {
	p, a := s.p, s.p.win.app
	source := gtk.NewDragSource()
	source.SetName(ours)
	source.SetActions(gdk.ActionMove)
	var from *tabDrag
	var shown gtk.Widgetter
	var hot float64
	source.ConnectPrepare(func(x, _ float64) *gdk.ContentProvider {
		t, g := s.at(x)
		switch {
		case t != nil:
			from, shown = &tabDrag{from: p, pages: []*adw.TabPage{t.page}}, t
		case g != nil:
			from, shown = &tabDrag{from: p, group: g.group}, g
			for _, t := range s.in(g.group) {
				from.pages = append(from.pages, t.page)
			}
		default:
			return nil
		}
		if b, ok := gtk.BaseWidget(shown).ComputeBounds(s.row); ok {
			hot = math.Max(0, x-float64(b.X()))
		}
		v := glib.InitValue(adw.GTypeTabView) // (NewValue makes it a plain GObject, which no target takes)
		v.SetObject(glib.InternObject(p.view))
		return gdk.NewContentProviderForValue(v)
	})
	source.ConnectDragBegin(func(gdk.Dragger) {
		a.carried, a.landed = from, nil
		source.SetIcon(gtk.NewWidgetPaintable(shown).CurrentImage(), int(hot), 16)
		gtk.BaseWidget(shown).AddCSSClass("carried")
	})
	source.ConnectDragCancel(func(_ gdk.Dragger, why gdk.DragCancelReason) bool {
		// Dropped on nothing: it gets a window of its own, if it hasn't one.
		if d := a.carried; d != nil && why != gdk.DragCancelUserCancelled && !(len(p.win.layout.panes()) == 1 && p.view.NPages() == len(d.pages)) {
			a.landed = func() {
				n := a.newWindow()
				d.land(n.firstPane(), 0, nil)
				n.Present()
			}
		}
		return false
	})
	source.ConnectDragEnd(func(gdk.Dragger, bool) {
		f := a.landed
		a.carried, a.landed = nil, nil
		if shown != nil {
			gtk.BaseWidget(shown).RemoveCSSClass("carried")
		}
		from, shown = nil, nil
		if f != nil { // the tab, or the pane, may not go away while it is in use here
			idle(f)
		}
	})
	return source
}

// short is a text with at most n characters.
func short(text string, n int) string {
	if r := []rune(text); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return text
}
