package ui

import (
	"cmp"
	"slices"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

// Tool windows, as in JetBrains' IDEs: To Do, New and an agent each have a place at the left,
// the right or the bottom of the panes, in the first or the second half of that side. A place
// shows one of them at a time. The bars at the window's edges have an icon for each: a click
// shows it or hides it, and dragging the icon to another part of a bar moves it there. Its
// header's ⋮ menu moves it too, or hides it. Sizes are kept, per window.

// toolPlace is where a tool window is: Side left, right or bottom; Second: the lower half of a
// side, or the right half of the bottom.
type toolPlace struct {
	Side   string `json:"side"`
	Second bool   `json:"second,omitempty"`
	Order  int    `json:"order,omitempty"` // among the icons of its place
}

func (p toolPlace) key() string {
	if p.Second {
		return p.Side + "2"
	}
	return p.Side
}

// toolsState is what a window keeps of its tool windows.
type toolsState struct {
	Places map[string]toolPlace `json:"places,omitempty"`
	Shown  []string             `json:"shown,omitempty"`
	Sizes  map[string]int       `json:"sizes,omitempty"`  // of a side's area, and ".split": of its second half
	Agent  *agentRef            `json:"agent,omitempty"`  // the agent the Agent tool window shows
	Hidden map[string][]string  `json:"hidden,omitempty"` // what of a tool window's header the user hid
	Order  map[string][]string  `json:"order,omitempty"`  // the order the user gave its header
}

// toolPart is something in a tool window's header that the user may hide.
type toolPart struct {
	key, name string
	w         gtk.Widgetter
}

// agentRef is an agent of a session, to show again after a restart.
type agentRef struct {
	Session string `json:"session"`
	ID      string `json:"id,omitempty"`
	ToolUse string `json:"toolUse,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Text    string `json:"text,omitempty"`
}

var placeNames = []struct {
	place toolPlace
	name  string
}{
	{toolPlace{Side: "left"}, "Left Top"}, {toolPlace{Side: "left", Second: true}, "Left Bottom"},
	{toolPlace{Side: "right"}, "Right Top"}, {toolPlace{Side: "right", Second: true}, "Right Bottom"},
	{toolPlace{Side: "bottom"}, "Bottom Left"}, {toolPlace{Side: "bottom", Second: true}, "Bottom Right"},
}

type toolWindow struct {
	id, title, icon string
	t               *tools
	place           toolPlace
	shown           bool
	frame           *gtk.Box // the header and the body
	head            *gtk.Box // the header's own part: title and actions
	body            *gtk.Box
	btn             *gtk.Button       // in an edge bar
	available       func() bool       // whether it has an icon (To Do: a list; an agent: one chosen)
	prepare         func() bool       // before it shows; false: it can't
	hidden          func()            // after it was hidden
	layout          *gtk.MenuButton   // in the header: where it is (its icon), and moving or hiding it
	parts           func() []toolPart // what is in its header, that the user may hide
}

type tools struct {
	w       *Window
	byID    map[string]*toolWindow
	slots   map[string]*gtk.Box // by place key
	areas   map[string]*gtk.Paned
	outer   map[string]*gtk.Paned // the pane that gives a side's area its size
	bars    map[string]*gtk.Box   // the edge bars' parts, by place key
	edges   [2]*gtk.Box           // the bars at the left and at the right
	sizes   map[string]int
	hidden  map[string]map[string]bool // by tool window, the parts of its header the user hid
	order   map[string][]string        // by tool window, the order of the parts of its header
	placing bool
	root    *gtk.Box
	zone    *gtk.Box // over the panes while a tool window is dragged: a drop there puts it at that side
	preview *gtk.Box // where it would go
}

// newTools puts the edge bars and the sides around center.
func newTools(w *Window, center gtk.Widgetter) *tools {
	t := &tools{w: w, byID: map[string]*toolWindow{}, slots: map[string]*gtk.Box{}, areas: map[string]*gtk.Paned{},
		outer: map[string]*gtk.Paned{}, bars: map[string]*gtk.Box{}, sizes: map[string]int{},
		hidden: map[string]map[string]bool{}, order: map[string][]string{}}
	for _, p := range placeNames {
		slot := vbox(0, "tool-slot")
		slot.SetVisible(false)
		slot.SetHExpand(true)
		slot.SetVExpand(true)
		t.slots[p.place.key()] = slot
	}
	area := func(side string, o gtk.Orientation) *gtk.Paned {
		p := gtk.NewPaned(o)
		p.SetStartChild(t.slots[side])
		p.SetEndChild(t.slots[side+"2"])
		p.SetShrinkStartChild(false)
		p.SetShrinkEndChild(false)
		p.SetVisible(false)
		t.areas[side] = p
		t.keepSize(p, side+".split", true)
		return p
	}
	left, right, bottom := area("left", gtk.OrientationVertical), area("right", gtk.OrientationVertical), area("bottom", gtk.OrientationHorizontal)
	left.SetSizeRequest(220, -1)
	right.SetSizeRequest(220, -1)
	bottom.SetSizeRequest(-1, 120)
	over := gtk.NewOverlay()
	over.SetChild(center)
	t.zone = vbox(0, "tool-zone")
	t.zone.SetVisible(false)
	t.preview = vbox(0, "tool-drop-preview")
	t.preview.SetVisible(false)
	over.AddOverlay(t.preview)
	over.AddOverlay(t.zone)
	t.dropZone()
	vBottom := t.pane(gtk.OrientationVertical, over, bottom, "bottom", false)
	hRight := t.pane(gtk.OrientationHorizontal, vBottom, right, "right", false)
	hLeft := t.pane(gtk.OrientationHorizontal, left, hRight, "left", true)
	hLeft.SetHExpand(true)
	t.root = hbox(0)
	t.edges[0] = t.edgeBar("left", "left2", "bottom")
	t.edges[1] = t.edgeBar("right", "right2", "bottom2")
	t.root.Append(t.edges[0])
	t.root.Append(hLeft)
	t.root.Append(t.edges[1])
	return t
}

// pane splits the center from a side's area, which keeps its size.
func (t *tools) pane(o gtk.Orientation, a, b gtk.Widgetter, side string, sideFirst bool) *gtk.Paned {
	p := gtk.NewPaned(o)
	p.SetStartChild(a)
	p.SetEndChild(b)
	p.SetResizeStartChild(!sideFirst)
	p.SetResizeEndChild(sideFirst)
	p.SetShrinkStartChild(false)
	p.SetShrinkEndChild(false)
	p.SetWideHandle(false)
	t.outer[side] = p
	t.keepSize(p, side, !sideFirst)
	return p
}

// keepSize remembers what the user makes a pane's start (or end) child.
func (t *tools) keepSize(p *gtk.Paned, key string, end bool) {
	// What laying out does to the position comes with a change of the pane's length (the window
	// or a side grew or shrank); a move without one is the user dragging the handle.
	last := 0
	p.NotifyProperty("position", func() {
		total := paneLength(p)
		was := last
		last = total
		if t.placing || total <= 0 || total != was || !gtk.BaseWidget(p.StartChild()).Visible() || !gtk.BaseWidget(p.EndChild()).Visible() {
			return
		}
		size := p.Position()
		if end {
			size = total - size
		}
		if size > 0 && t.sizes[key] != size {
			t.sizes[key] = size
			t.w.app.Save()
		}
	})
}

func paneLength(p *gtk.Paned) int {
	if p.Orientation() == gtk.OrientationVertical {
		return p.Height()
	}
	return p.Width()
}

// size gives the panes the sizes kept, once the window has room for them.
func (t *tools) size() {
	t.sizeAfter(30, 0)
}

// sizeAfter gives the sizes after ms; while the window is too small for them (it is still
// being made, or maximized), it tries again, for up to 3 seconds, and then makes do.
func (t *tools) sizeAfter(ms, tries int) {
	after(uint(ms), func() bool {
		t.placing = true
		defer func() { t.placing = false }()
		set := func(p *gtk.Paned, key string, end bool, def, room int) bool {
			total := paneLength(p)
			if total <= 0 {
				return false
			}
			want := cmp.Or(t.sizes[key], def)
			if want > total-room && tries < 30 {
				return false
			}
			size := min(want, total-room)
			if end {
				p.SetPosition(total - size)
			} else {
				p.SetPosition(size)
			}
			return true
		}
		ok := true
		for _, side := range []string{"left", "right", "bottom"} {
			if !t.areas[side].Visible() {
				continue
			}
			def, room := todoWidth, 320
			if side == "bottom" {
				def, room = 260, 160
			}
			ok = set(t.outer[side], side, side != "left", def, room) && ok
			if t.slots[side].Visible() && t.slots[side+"2"].Visible() {
				ok = set(t.areas[side], side+".split", true, paneLength(t.areas[side])/2, 90) && ok
			}
		}
		if !ok {
			t.sizeAfter(100, tries+1)
		}
		return false
	})
}

// add makes a tool window, at its place.
func (t *tools) add(id, title, icon string, place toolPlace) *toolWindow {
	tw := &toolWindow{id: id, title: title, icon: icon, t: t, place: place, frame: vbox(0, "tool-window"),
		head: hbox(6, "tool-head-own"), body: vbox(0, "tool-body"), available: func() bool { return true }}
	tw.head.SetHExpand(true)
	row := hbox(4, "tool-head")
	row.Append(tw.head)
	tw.layout = gtk.NewMenuButton()
	tw.layout.SetTooltipText("Move or hide " + title)
	tw.layout.AddCSSClass("flat")
	tw.layout.AddCSSClass("tool-layout")
	tw.layout.SetVAlign(gtk.AlignCenter)
	tw.layout.SetCreatePopupFunc(func(b *gtk.MenuButton) { b.SetPopover(tw.menu()) })
	tw.showPlace()
	row.Append(tw.layout)
	tw.frame.Append(row)
	tw.body.SetVExpand(true)
	tw.frame.Append(tw.body)
	tw.frame.SetVExpand(true)
	tw.frame.SetHExpand(true)
	row.AddController(t.dragFrom(tw))
	tw.btn = iconButton(icon, title, func() { t.toggle(tw.id) })
	tw.btn.AddCSSClass("tool-button")
	tw.btn.AddController(t.dragFrom(tw))
	click := gtk.NewGestureClick()
	click.SetButton(3)
	click.ConnectPressed(func(int, float64, float64) {
		pop := tw.menu()
		pop.SetParent(tw.btn)
		pop.ConnectClosed(func() { idle(pop.Unparent) })
		pop.Popup()
	})
	tw.btn.AddController(click)
	t.byID[id] = tw
	t.bars[place.key()].Append(tw.btn)
	return tw
}

// showPlace gives the layout button the icon of where it is.
func (tw *toolWindow) showPlace() {
	icon := map[string]string{"left": "sidebar-show-symbolic", "right": "sidebar-show-right-symbolic"}[tw.place.Side]
	tw.layout.SetIconName(cmp.Or(icon, "view-dual-symbolic"))
}

// setTitle names it: its icon's tooltip, and its menu.
func (tw *toolWindow) setTitle(title string) {
	tw.title = title
	tw.btn.SetTooltipText(title)
}

// menu moves it, or hides it.
func (tw *toolWindow) menu() *gtk.Popover {
	pop, items := gtk.NewPopover(), vbox(0, "split-menu")
	item := func(text string, f func()) *gtk.Button {
		b := gtk.NewButton()
		l := label(text)
		l.SetXAlign(0)
		b.SetChild(l)
		b.AddCSSClass("flat")
		b.ConnectClicked(func() { pop.Popdown(); f() })
		items.Append(b)
		return b
	}
	for _, p := range placeNames {
		if p.place.key() == tw.place.key() {
			continue
		}
		place := p.place
		item("Move to "+p.name, func() { tw.t.move(tw.id, place, -1) })
	}
	items.Append(separator())
	if tw.parts != nil {
		if parts := tw.parts(); len(parts) > 0 {
			head := label("Show in Header", "heading", "tool-menu-heading")
			head.SetXAlign(0)
			head.SetTooltipText("Untick to hide; drag ⠿ to change the order")
			items.Append(head)
			rows := vbox(0)
			items.Append(rows)
			tw.fillPartRows(rows)
			items.Append(separator())
		}
	}
	if tw.shown {
		item("Hide", func() { tw.t.hide(tw.id) })
	} else {
		item("Show", func() { tw.t.show(tw.id) })
	}
	pop.SetChild(items)
	return pop
}

// dragFrom lets the icon, or the header, be dragged to a place in a bar.
func (t *tools) dragFrom(tw *toolWindow) *gtk.DragSource {
	d := gtk.NewDragSource()
	d.SetActions(gdk.ActionMove)
	d.ConnectPrepare(func(x, y float64) *gdk.ContentProvider {
		return gdk.NewContentProviderForValue(glib.NewValue("tool:" + tw.id))
	})
	d.ConnectDragBegin(func(gdk.Dragger) {
		t.zone.SetVisible(true)
		for _, e := range t.edges {
			e.SetVisible(true)
			e.AddCSSClass("tool-dragging")
		}
	})
	d.ConnectDragEnd(func(gdk.Dragger, bool) {
		t.zone.SetVisible(false)
		t.preview.SetVisible(false)
		for _, e := range t.edges {
			e.RemoveCSSClass("tool-dragging")
		}
		t.update()
	})
	return d
}

// dropZone takes a tool window dropped on the panes to the side it is dropped at: the left or
// right third, top or bottom half; or the bottom, left or right half.
func (t *tools) dropZone() {
	at := func(x, y float64) (toolPlace, [4]int) {
		w, h := float64(t.zone.Width()), float64(t.zone.Height())
		fx, fy := x/max(w, 1), y/max(h, 1)
		side := int(w * 0.3)
		switch {
		case fy > 0.75 && fx > 0.25 && fx < 0.75 || fy > 0.85:
			second := fx > 0.5
			m := [4]int{0, int(h * 0.7), int(w / 2), 0} // start, top, end, bottom margins
			if second {
				m = [4]int{int(w / 2), int(h * 0.7), 0, 0}
			}
			return toolPlace{Side: "bottom", Second: second}, m
		case fx < 0.5:
			if fy > 0.5 {
				return toolPlace{Side: "left", Second: true}, [4]int{0, int(h / 2), int(w) - side, 0}
			}
			return toolPlace{Side: "left"}, [4]int{0, 0, int(w) - side, int(h / 2)}
		}
		if fy > 0.5 {
			return toolPlace{Side: "right", Second: true}, [4]int{int(w) - side, int(h / 2), 0, 0}
		}
		return toolPlace{Side: "right"}, [4]int{int(w) - side, 0, 0, int(h / 2)}
	}
	drop := gtk.NewDropTarget(glib.TypeString, gdk.ActionMove)
	drop.ConnectMotion(func(x, y float64) gdk.DragAction {
		_, m := at(x, y)
		t.preview.SetMarginStart(m[0])
		t.preview.SetMarginTop(m[1])
		t.preview.SetMarginEnd(m[2])
		t.preview.SetMarginBottom(m[3])
		t.preview.SetVisible(true)
		return gdk.ActionMove
	})
	drop.ConnectLeave(func() { t.preview.SetVisible(false) })
	drop.ConnectDrop(func(v *glib.Value, x, y float64) bool {
		s, _ := v.GoValue().(string)
		if len(s) < 5 || s[:5] != "tool:" {
			return false
		}
		place, _ := at(x, y)
		id := s[5:]
		t.move(id, place, -1)
		t.show(id)
		return true
	})
	t.zone.AddController(drop)
}

// edgeBar is a bar at the edge of the window: icons of the top half, of the bottom half, and
// at its foot those of the bottom side.
func (t *tools) edgeBar(first, second, foot string) *gtk.Box {
	bar := vbox(2, "tool-bar")
	for i, key := range []string{first, second, foot} {
		part := vbox(2, "tool-bar-part")
		t.bars[key] = part
		if i == 2 {
			part.SetVExpand(true)
			part.SetVAlign(gtk.AlignEnd)
		}
		if i == 1 {
			bar.Append(separator())
		}
		bar.Append(part)
		drop := gtk.NewDropTarget(glib.TypeString, gdk.ActionMove)
		place := toolPlace{Side: placeOf(key).Side, Second: placeOf(key).Second}
		drop.ConnectDrop(func(v *glib.Value, x, y float64) bool {
			s, _ := v.GoValue().(string)
			if len(s) < 5 || s[:5] != "tool:" {
				return false
			}
			t.move(s[5:], place, t.indexAt(part, y))
			return true
		})
		part.AddController(drop)
	}
	return bar
}

func placeOf(key string) toolPlace {
	if len(key) > 0 && key[len(key)-1] == '2' {
		return toolPlace{Side: key[:len(key)-1], Second: true}
	}
	return toolPlace{Side: key}
}

// indexAt is where in a part of a bar a drop at y goes.
func (t *tools) indexAt(part *gtk.Box, y float64) int {
	i := 0
	for c := part.FirstChild(); c != nil; c = gtk.BaseWidget(c).NextSibling() {
		w := gtk.BaseWidget(c)
		if !w.Visible() {
			continue
		}
		_, cy, ok := w.TranslateCoordinates(part, 0, float64(w.Height())/2)
		if ok && y < cy {
			return i
		}
		i++
	}
	return i
}

// toolsIn are the tool windows of a place, in their order.
func (t *tools) toolsIn(key string) (out []*toolWindow) {
	for _, tw := range t.byID {
		if tw.place.key() == key {
			out = append(out, tw)
		}
	}
	slices.SortFunc(out, func(a, b *toolWindow) int { return cmp.Or(a.place.Order-b.place.Order, cmp.Compare(a.id, b.id)) })
	return out
}

// move puts it at a place, at index i among its icons (-1: last). Shown, it shows there.
func (t *tools) move(id string, place toolPlace, i int) {
	tw := t.byID[id]
	if tw == nil {
		return
	}
	shown := tw.shown
	if shown {
		t.detach(tw)
	}
	others := slices.DeleteFunc(t.toolsIn(place.key()), func(o *toolWindow) bool { return o == tw })
	if i < 0 || i > len(others) {
		i = len(others)
	}
	others = slices.Insert(others, i, tw)
	tw.place = toolPlace{Side: place.Side, Second: place.Second}
	tw.showPlace()
	for n, o := range others {
		o.place.Order = n
	}
	part := t.bars[place.key()]
	if p := tw.btn.Parent(); p != nil {
		p.(*gtk.Box).Remove(tw.btn)
	}
	for _, o := range others {
		if o.btn.Parent() != nil {
			part.Remove(o.btn)
		}
	}
	for _, o := range others {
		part.Append(o.btn)
	}
	if shown {
		t.show(id)
	}
	t.update()
	t.w.app.Save()
}

func (t *tools) isShown(id string) bool { tw := t.byID[id]; return tw != nil && tw.shown }

func (t *tools) toggle(id string) {
	if t.isShown(id) {
		t.hide(id)
	} else {
		t.show(id)
	}
}

// show puts it in its place, in place of the one there.
func (t *tools) show(id string) {
	tw := t.byID[id]
	if tw == nil || tw.shown {
		return
	}
	if tw.prepare != nil && !tw.prepare() {
		return
	}
	for _, o := range t.toolsIn(tw.place.key()) {
		if o.shown {
			t.hide(o.id)
		}
	}
	slot := t.slots[tw.place.key()]
	slot.Append(tw.frame)
	tw.shown = true
	t.update()
	t.size()
	t.w.app.Save()
}

// detach takes it out of its place, without saying it is hidden.
func (t *tools) detach(tw *toolWindow) {
	if p := tw.frame.Parent(); p != nil {
		p.(*gtk.Box).Remove(tw.frame)
	}
	tw.shown = false
}

func (t *tools) hide(id string) {
	tw := t.byID[id]
	if tw == nil || !tw.shown {
		return
	}
	focused := tw.frame.StateFlags()&gtk.StateFlagFocusWithin != 0
	t.detach(tw)
	t.update()
	t.size()
	if focused && t.w.active != nil {
		t.w.activate(t.w.active)
	}
	if tw.hidden != nil {
		tw.hidden()
	}
	t.w.app.Save()
}

// update shows the places with a tool window, the icons that have one, and the bars with icons.
func (t *tools) update() {
	for key, slot := range t.slots {
		slot.SetVisible(slot.FirstChild() != nil)
		_ = key
	}
	for side, a := range t.areas {
		a.SetVisible(t.slots[side].Visible() || t.slots[side+"2"].Visible())
	}
	for _, tw := range t.byID {
		tw.btn.SetVisible(tw.available())
		setClass(tw.btn, "tool-shown", tw.shown)
	}
	for _, e := range t.edges {
		any := false
		for c := e.FirstChild(); c != nil; c = gtk.BaseWidget(c).NextSibling() {
			part, ok := c.(*gtk.Box)
			if !ok {
				continue
			}
			for b := part.FirstChild(); b != nil; b = gtk.BaseWidget(b).NextSibling() {
				any = any || gtk.BaseWidget(b).Visible()
			}
		}
		e.SetVisible(any || e.HasCSSClass("tool-dragging"))
	}
}

// fillPartRows makes a row for each part of the header, in its order: a handle to drag it to
// another place, and a tick to show it or hide it.
func (tw *toolWindow) fillPartRows(rows *gtk.Box) {
	t := tw.t
	for c := rows.FirstChild(); c != nil; c = rows.FirstChild() {
		rows.Remove(c)
	}
	for _, p := range t.ordered(tw) {
		key := p.key
		row := hbox(2, "tool-part-row")
		grip := gtk.NewImageFromIconName("list-drag-handle-symbolic")
		grip.AddCSSClass("dim-label")
		grip.SetCursorFromName("grab")
		row.Append(grip)
		c := gtk.NewCheckButtonWithLabel(p.name)
		c.AddCSSClass("todo-menu-check")
		c.SetHExpand(true)
		c.SetActive(!t.hidden[tw.id][key])
		c.ConnectToggled(func() { t.hidePart(tw, key, !c.Active()) })
		row.Append(c)
		drag := gtk.NewDragSource()
		drag.SetActions(gdk.ActionMove)
		drag.ConnectPrepare(func(x, y float64) *gdk.ContentProvider {
			return gdk.NewContentProviderForValue(glib.NewValue("part:" + key))
		})
		row.AddController(drag)
		drop := gtk.NewDropTarget(glib.TypeString, gdk.ActionMove)
		drop.ConnectDrop(func(v *glib.Value, x, y float64) bool {
			s, _ := v.GoValue().(string)
			if len(s) < 6 || s[:5] != "part:" || s[5:] == key {
				return false
			}
			t.movePart(tw, s[5:], key, y > float64(row.Height())/2)
			idle(func() { tw.fillPartRows(rows) })
			return true
		})
		row.AddController(drop)
		rows.Append(row)
	}
}

// ordered are the parts of a tool window's header in the order the user gave them.
func (t *tools) ordered(tw *toolWindow) []toolPart {
	parts := tw.parts()
	at := func(key string) int {
		if i := slices.Index(t.order[tw.id], key); i >= 0 {
			return i
		}
		return len(t.order[tw.id]) + slices.IndexFunc(parts, func(p toolPart) bool { return p.key == key })
	}
	slices.SortStableFunc(parts, func(a, b toolPart) int { return at(a.key) - at(b.key) })
	return parts
}

// movePart puts a part of the header before another one, or after it.
func (t *tools) movePart(tw *toolWindow, key, by string, after bool) {
	var keys []string
	for _, p := range t.ordered(tw) {
		if p.key != key {
			keys = append(keys, p.key)
		}
	}
	i := slices.Index(keys, by)
	if i < 0 {
		return
	}
	if after {
		i++
	}
	t.order[tw.id] = slices.Insert(keys, i, key)
	t.showParts(tw)
	t.w.app.Save()
}

// hidePart hides a part of a tool window's header, or shows it again.
func (t *tools) hidePart(tw *toolWindow, key string, hide bool) {
	if t.hidden[tw.id] == nil {
		t.hidden[tw.id] = map[string]bool{}
	}
	if hide {
		t.hidden[tw.id][key] = true
	} else {
		delete(t.hidden[tw.id], key)
	}
	t.showParts(tw)
	t.w.app.Save()
}

// showParts shows the parts of a tool window's header that the user didn't hide.
func (t *tools) showParts(tw *toolWindow) {
	if tw.parts == nil {
		return
	}
	parts := t.ordered(tw)
	for _, p := range parts {
		gtk.BaseWidget(p.w).SetVisible(!t.hidden[tw.id][p.key])
	}
	// The order: in each box, the parts take the places that parts have there, in their order;
	// what else is there (a gap, a spinner) stays where it is.
	byBox := map[uintptr][]gtk.Widgetter{}
	var boxes []gtk.Widgetter
	for _, p := range parts {
		box := gtk.BaseWidget(p.w).Parent()
		if box == nil {
			continue
		}
		id := glib.InternObject(box).Native()
		if _, seen := byBox[id]; !seen {
			boxes = append(boxes, box)
		}
		byBox[id] = append(byBox[id], p.w)
	}
	for _, box := range boxes {
		mine := byBox[glib.InternObject(box).Native()]
		isMine := func(w gtk.Widgetter) bool {
			return slices.ContainsFunc(mine, func(m gtk.Widgetter) bool { return glib.InternObject(m).Native() == glib.InternObject(w).Native() })
		}
		var all []gtk.Widgetter
		next := 0
		for c := gtk.BaseWidget(box).FirstChild(); c != nil; c = gtk.BaseWidget(c).NextSibling() {
			if isMine(c) {
				all = append(all, mine[next])
				next++
			} else {
				all = append(all, c)
			}
		}
		var prev gtk.Widgetter
		for _, w := range all {
			gtk.BaseWidget(w).InsertAfter(box, prev)
			prev = w
		}
	}
}

// state is what is kept of them.
func (t *tools) state() *toolsState {
	st := &toolsState{Places: map[string]toolPlace{}, Sizes: map[string]int{}}
	for id, tw := range t.byID {
		st.Places[id] = tw.place
		if tw.shown {
			st.Shown = append(st.Shown, id)
		}
	}
	slices.Sort(st.Shown)
	for k, v := range t.sizes {
		st.Sizes[k] = v
	}
	for id, keys := range t.order {
		if st.Order == nil {
			st.Order = map[string][]string{}
		}
		st.Order[id] = keys
	}
	for id, parts := range t.hidden {
		for k := range parts {
			if st.Hidden == nil {
				st.Hidden = map[string][]string{}
			}
			st.Hidden[id] = append(st.Hidden[id], k)
		}
		slices.Sort(st.Hidden[id])
	}
	return st
}

// restore puts them where they were, and gives them back their sizes; shown ones show later.
func (t *tools) restore(st *toolsState) {
	if st == nil {
		return
	}
	for id, keys := range st.Order {
		t.order[id] = keys
	}
	for id, keys := range st.Hidden {
		t.hidden[id] = map[string]bool{}
		for _, k := range keys {
			t.hidden[id][k] = true
		}
	}
	for k, v := range st.Sizes {
		if (k == "left" || k == "right") && v <= 220 {
			continue // the least a side can be: what laying out gave it, before only drags were kept
		}
		t.sizes[k] = v
	}
	for id, p := range st.Places {
		if tw := t.byID[id]; tw != nil && slices.ContainsFunc(placeNames, func(n struct {
			place toolPlace
			name  string
		}) bool {
			return n.place.key() == p.key()
		}) {
			t.move(id, p, p.Order)
		}
	}
}

func setClass(wd gtk.Widgetter, class string, on bool) {
	if on {
		gtk.BaseWidget(wd).AddCSSClass(class)
	} else {
		gtk.BaseWidget(wd).RemoveCSSClass(class)
	}
}
