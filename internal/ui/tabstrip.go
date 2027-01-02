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
	row    *gtk.Box // the tabs
	tabs   []*stripTab
	due    bool // sync runs soon
	show   bool // and scrolls to the selected tab
	marked gtk.Widgetter
	hover  *stripTab // something that is dragged is over it
}

// stripTab is a tab in it.
type stripTab struct {
	*gtk.Box
	page   *adw.TabPage
	fold   *gtk.Button // the first of a group folds it
	rest   *hiddenTabs // and shows, when folded, what the others are at
	icon   *gtk.Image
	busy   *adw.Spinner
	title  *gtk.Label
	group  *tabGroup
	follow []glib.SignalHandle // of the page
}

// hiddenTabs says how many tabs of a folded group don't show, and what they are at.
type hiddenTabs struct {
	*gtk.Box
	count *gtk.Label
	icon  *gtk.Image
	busy  *adw.Spinner
}

func newTabStrip(p *pane, end gtk.Widgetter) *tabStrip {
	s := &tabStrip{Box: hbox(0, "tab-strip"), p: p, scroll: gtk.NewScrolledWindow(), row: hbox(0, "strip-row")}
	s.scroll.SetPolicy(gtk.PolicyExternal, gtk.PolicyNever)
	s.scroll.SetHExpand(true)
	s.scroll.SetChild(s.row)
	s.Append(s.scroll)
	gtk.BaseWidget(end).SetVAlign(gtk.AlignCenter)
	gtk.BaseWidget(end).AddCSSClass("strip-end")
	s.Append(end)

	click := gtk.NewGestureClick()
	click.SetButton(0)
	var again *stripTab // the title of a group, pressed while it was the tab in use
	click.ConnectPressed(func(n int, x, y float64) {
		t := s.at(x)
		again = nil
		if t == nil || click.CurrentButton() == gdk.BUTTON_PRIMARY && s.onButton(x, y) {
			return
		}
		switch click.CurrentButton() {
		case gdk.BUTTON_PRIMARY:
			if n == 1 && t.HasCSSClass("first") && t.page.Selected() && p.win.tab() == p.tab() {
				again = t
			}
			p.view.SetSelectedPage(t.page)
			idle(p.focus)
		case gdk.BUTTON_SECONDARY:
			p.tabMenu(t, x)
		}
	})
	click.ConnectReleased(func(_ int, x, _ float64) { // (not after a drag)
		switch t := s.at(x); {
		case t == nil:
		case click.CurrentButton() == gdk.BUTTON_MIDDLE:
			p.view.ClosePage(t.page)
		case t == again && t.group != nil:
			p.win.app.fold(t.group, !t.group.Folded)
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

// onButton is whether a button of a tab is there: a click on it doesn't go to the tab.
func (s *tabStrip) onButton(x, y float64) bool {
	for w := s.row.Pick(x, y, gtk.PickDefault); w != nil; w = gtk.BaseWidget(w).Parent() {
		switch w.(type) {
		case *gtk.Button:
			return true
		case *gtk.Box:
			return false
		}
	}
	return false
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
	p.dissolve()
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
		place(t)
		tabs = append(tabs, t)
	}
	s.tabs = tabs
	for i, t := range tabs {
		first := t.group != nil && (i == 0 || tabs[i-1].group != t.group)
		// The next one of its group that shows: in a folded group that is only the open one.
		var next *stripTab
		for _, o := range tabs[i+1:] {
			if t.group == nil || o.group != t.group {
				break
			}
			if !t.group.Folded || o.page.Selected() {
				next = o
				break
			}
		}
		last := t.group != nil && next == nil
		t.refresh(p.win.app.tab(t.page), first, last)
		setClass(t, "behind", next != nil && next.page.Selected()) // the next one's shade is on it
		setClass(t, "joined", t.group != nil && slices.ContainsFunc(s.in(t.group), func(t *stripTab) bool { return t.page.Selected() }))
		if first {
			t.rest.refresh(s.in(t.group)[1:], t.group.Folded)
		}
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
	t := &stripTab{Box: hbox(6, "strip-tab"), page: page, rest: newHiddenTabs(), icon: gtk.NewImage(), busy: adw.NewSpinner(), title: label("")}
	t.SetHExpand(true)
	t.fold = gtk.NewButton()
	t.fold.SetCSSClasses([]string{"flat", "circular", "strip-fold"})
	t.fold.SetVAlign(gtk.AlignCenter)
	t.fold.SetFocusOnClick(false)
	t.fold.ConnectClicked(func() {
		if g := t.group; g != nil {
			s.p.win.app.fold(g, !g.Folded)
		}
	})
	t.Append(t.fold)
	t.title.SetEllipsize(pango.EllipsizeEnd)
	t.title.SetMaxWidthChars(1) // all tabs are as wide, whatever their titles
	t.title.SetHExpand(true)
	t.Append(t.busy)
	t.Append(t.icon)
	t.Append(t.title)
	t.Append(t.rest)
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

// refresh shows the page as it is. The first tab of a group is its title; the others stand lower
// beside it, without icons of their own.
func (t *stripTab) refresh(of tab, first, last bool) {
	page, on, member := t.page, t.page.Selected(), t.group != nil && !first
	c, _ := of.(*Conversation)
	title, icon, state := page.Title(), page.Icon(), ""
	switch {
	case member && of != nil:
		title, icon = of.Label(), nil
		if c != nil {
			state = stateIcon(c.S)
		}
	case c != nil && c.side != nil && t.group == nil:
		title = "↳ " + title
	}
	if title != t.title.Text() {
		t.title.SetText(title)
	}
	t.title.SetTooltipText(page.Tooltip())
	t.busy.SetVisible(page.Loading())
	if state != "" {
		t.icon.SetFromIconName(state)
	} else if icon != nil {
		t.icon.SetFromGIcon(icon)
	}
	t.icon.SetVisible((icon != nil || state != "") && !page.Loading())
	setClass(t, "selected", on)
	setClass(t, "attention", page.NeedsAttention())
	setClass(t, "first", first)
	setClass(t, "member", member)
	setClass(t, "last", last)
	width := 120
	if member {
		width = 90
	}
	t.SetSizeRequest(width, -1)
	t.fold.SetVisible(first)
	t.rest.SetVisible(first && t.group.Folded)
	if first {
		if t.group.Folded {
			t.fold.SetIconName("pan-end-symbolic")
			t.fold.SetTooltipText("Show the group's tabs")
		} else {
			t.fold.SetIconName("pan-down-symbolic")
			t.fold.SetTooltipText("Fold the group")
		}
	}
	if t.group != nil {
		t.group.paint(t)
	}
	t.SetVisible(on || !member || !t.group.Folded) // the one that shows always has its tab
}

func newHiddenTabs() *hiddenTabs {
	h := &hiddenTabs{Box: hbox(4, "strip-rest"), count: label(""), icon: gtk.NewImageFromIconName("dialog-question-symbolic"), busy: adw.NewSpinner()}
	h.SetVAlign(gtk.AlignCenter)
	h.Append(h.busy)
	h.Append(h.icon)
	h.Append(h.count)
	return h
}

func (h *hiddenTabs) refresh(tabs []*stripTab, folded bool) {
	n, waits, news, busy := 0, false, false, false
	for _, t := range tabs {
		if !folded || t.page.Selected() {
			continue // it has its tab
		}
		n++
		if c := theApp.conversation(t.page); c != nil {
			waits = waits || c.S.State() == "waiting"
		}
		news = news || t.page.NeedsAttention()
		busy = busy || t.page.Loading()
	}
	h.SetVisible(n > 0)
	h.count.SetText("+" + strconv.Itoa(n))
	h.icon.SetVisible(waits)
	h.busy.SetVisible(busy && !waits)
	setClass(h, "attention", news)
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

// at is the tab at this place in the row.
func (s *tabStrip) at(x float64) *stripTab {
	for _, it := range s.items() {
		if x >= it.from && x < it.to {
			return s.tabs[it.index]
		}
	}
	return nil
}

// --- where something is dropped --------------------------------------------------------------

// stripItem is a tab that shows in the row.
type stripItem struct {
	from, to    float64
	index       int
	group       *tabGroup // nil: none
	first, past int       // the group's first tab, and the one after its last
	last        bool      // nothing of its group shows after it
}

func (s *tabStrip) items() []stripItem {
	var out []stripItem
	first := 0
	for i, t := range s.tabs {
		if i == 0 || t.group == nil || t.group != s.tabs[i-1].group {
			first = i
		}
		b, ok := t.ComputeBounds(s.row)
		if !ok || !t.Visible() {
			continue
		}
		it := stripItem{from: float64(b.X()), to: float64(b.X() + b.Width()), index: i, group: t.group}
		if t.group != nil {
			it.first, it.past, it.last = first, first+len(s.in(t.group)), true
			if n := len(out); n > 0 && out[n-1].group == t.group {
				out[n-1].last = false
			}
		}
		out = append(out, it)
	}
	return out
}

// tabSpot is where tabs would go: before the one with this index, into this group.
type tabSpot struct {
	index int
	into  *tabGroup // nil: in no group, or with side "into" in a new one with the tab it is on
	on    int       // the item that shows it
	side  string    // and where: "before", "after", or "into" it
}

// dropSpot is the place for a dragged tab, or a whole group, at x. The middle of a tab without a
// group makes one of the two. Near the end of a group is a place in it and, at the very end, one
// after it; its first tab stays the first.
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
	if it.group == nil {
		switch {
		case !whole && part > 0.3 && part < 0.7:
			return tabSpot{it.index + 1, nil, on, "into"}
		case part < 0.5:
			return tabSpot{it.index, nil, on, "before"}
		}
		return tabSpot{it.index + 1, nil, on, "after"}
	}
	if whole { // never into another group: before it or after it
		a, b := on, on
		for a > 0 && items[a-1].group == it.group {
			a--
		}
		for b < len(items)-1 && items[b+1].group == it.group {
			b++
		}
		if x < (items[a].from+items[b].to)/2 {
			return tabSpot{it.first, nil, a, "before"}
		}
		return tabSpot{it.past, nil, b, "after"}
	}
	switch first := it.index == it.first; {
	case first && part < 0.3:
		return tabSpot{it.first, nil, on, "before"}
	case it.last && part > 0.75:
		return tabSpot{it.past, nil, on, "after"}
	case first && it.group.Folded:
		return tabSpot{it.past, it.group, on, "into"}
	case !first && part < 0.5:
		return tabSpot{it.index, it.group, on, "before"}
	}
	return tabSpot{it.index + 1, it.group, on, "after"}
}

// mark shows where a tab would go; nil: nowhere.
func (s *tabStrip) mark(at *tabSpot, items []stripItem) {
	if s.marked != nil {
		for _, class := range []string{"drop-before", "drop-after", "drop-into"} {
			gtk.BaseWidget(s.marked).RemoveCSSClass(class)
		}
		s.marked = nil
	}
	if at == nil || at.on < 0 {
		return
	}
	s.marked = s.tabs[items[at.on].index]
	gtk.BaseWidget(s.marked).AddCSSClass("drop-" + at.side)
}

// drags lets tabs be dragged from it and dropped on it, and a task on a tab.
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
		at, items := aim(x)
		s.mark(nil, nil)
		d := a.carried
		var with *adw.TabPage
		if at.side == "into" && at.into == nil {
			if with = s.tabs[items[at.on].index].page; d.has(with) {
				return true // on itself
			}
		}
		a.landed = func() {
			into := at.into
			if t := a.tab(with); t != nil && t.in() == p {
				into = p.win.newGroup()
				t.setGroup(into)
			}
			d.land(p, at.index, into)
		}
		return true
	})
	control(s.scroll, drop)

	task := gtk.NewDropTarget(glib.TypeString, gdk.ActionCopy)
	under := func(x float64) *Conversation {
		t := s.at(x + s.scroll.HAdjustment().Value())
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
		t := s.at(x + s.scroll.HAdjustment().Value())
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

// dragSource drags the tab that the pointer is on, with its group if it is the first of one.
func (s *tabStrip) dragSource() *gtk.DragSource {
	p, a := s.p, s.p.win.app
	source := gtk.NewDragSource()
	source.SetName(ours)
	source.SetActions(gdk.ActionMove)
	var from *tabDrag
	var shown gtk.Widgetter
	var hot float64
	source.ConnectPrepare(func(x, _ float64) *gdk.ContentProvider {
		t := s.at(x)
		if t == nil {
			return nil
		}
		from, shown = &tabDrag{from: p, pages: []*adw.TabPage{t.page}}, t
		if t.HasCSSClass("first") { // the group goes along
			from.group, from.pages = t.group, nil
			for _, o := range s.in(t.group) {
				from.pages = append(from.pages, o.page)
			}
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
