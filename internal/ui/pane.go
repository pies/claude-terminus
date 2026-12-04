package ui

import (
	"strings"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"claude-terminus/internal/claude"
)

// pane is a part of the window with tabs of its own.
type pane struct {
	*gtk.Box
	win  *Window
	view *adw.TabView
	bar  *adw.TabBar
	came *adw.TabPage // the tab that came last
	gone bool
}

// tabMenu has the windows a tab can move to in a menu of its own, filled when it opens.
func tabMenu(windows *gio.Menu) *gio.Menu {
	menu := gio.NewMenu()
	for _, section := range [][][2]string{
		{{"Split Right", "win.split-right"}, {"Split Down", "win.split-down"}},
		{{"Move to Other Pane", "win.tab-to-other"}, {"Move to Window", ""}},
		{{"Rename…", "win.rename-tab"}, {"Copy Session ID", "win.copy-id"}, {"Open Folder", "win.open-folder"}},
		{{"Close", "win.close-tab"}},
	} {
		part := gio.NewMenu()
		for _, item := range section {
			if item[1] == "" {
				part.AppendSubmenu(item[0], windows)
			} else {
				part.Append(item[0], item[1])
			}
		}
		menu.AppendSection("", part)
	}
	return menu
}

func (w *Window) newPane() *pane {
	p := &pane{Box: vbox(0, "group"), win: w, view: adw.NewTabView(), bar: adw.NewTabBar()}
	p.view.SetShortcuts(adw.TabViewShortcutNone) // ours are in appKeys
	windows := gio.NewMenu()
	p.view.SetMenuModel(tabMenu(windows))
	p.view.SetVExpand(true)
	p.bar.SetView(p.view)
	p.bar.SetAutohide(false)
	p.bar.SetExpandTabs(true) // long titles fit
	p.bar.SetEndActionWidget(p.buttons())
	p.SetSizeRequest(200, 120)
	p.Append(p.bar)
	p.Append(p.view)

	focus := gtk.NewEventControllerFocus()
	focus.ConnectEnter(func() { w.activate(p) })
	p.AddController(focus)
	click := gtk.NewGestureClick()
	click.SetPropagationPhase(gtk.PhaseCapture)
	click.ConnectPressed(func(int, float64, float64) { glib.IdleAdd(p.focus) })
	p.bar.AddController(click)

	p.view.ConnectClosePage(func(page *adw.TabPage) bool { p.closePage(page); return true })
	p.view.ConnectSetupMenu(func(page *adw.TabPage) {
		if page != nil { // the menu's actions are for the current tab (nil: the menu closes)
			p.view.SetSelectedPage(page)
			w.activate(p)
			w.fillWindows(windows)
		} else {
			p.refocus()
		}
	})
	// A tab dropped on a conversation goes into that pane. It cannot be taken here: it is in
	// no view now, and libadwaita asks for a window for it next.
	drop := gtk.NewDropTarget(adw.GTypeTabPage, gdk.ActionMove)
	drop.ConnectDrop(func(*glib.Value, float64, float64) bool {
		w.app.dropOn = p
		glib.TimeoutAdd(1000, func() bool { w.app.dropOn = nil; return false })
		return true
	})
	p.view.AddController(drop)
	p.view.ConnectCreateWindow(func() *adw.TabView {
		to := w.app.dropOn
		w.app.dropOn = nil
		if to != nil && !to.gone && !to.win.closing {
			glib.IdleAdd(func() {
				if c := w.app.conversation(to.came); !to.gone && c != nil && c.pane == to {
					to.view.SetSelectedPage(to.came)
					to.win.activate(to)
					to.focus()
				}
			})
			return to.view
		}
		n := w.app.newWindow()
		n.firstPane()
		n.Present()
		return n.active.view
	})
	p.view.ConnectPageAttached(func(page *adw.TabPage, _ int) {
		p.came = page
		if c := w.app.conversation(page); c != nil {
			p.adopt(c)
		}
		glib.IdleAdd(func() {
			if !p.gone {
				alignTitles(p.bar.FirstChild())
			}
		})
		w.app.Save()
	})
	p.view.ConnectPageDetached(func(page *adw.TabPage, _ int) {
		p.came = nil
		if c := w.app.conversation(page); c != nil && c.pane == p {
			c.pane = nil
		}
		w.app.Save()
		glib.IdleAdd(p.dropIfEmpty)
	})
	p.view.ConnectPageReordered(func(*adw.TabPage, int) { w.app.Save() })
	p.view.NotifyProperty("selected-page", func() { glib.IdleAdd(p.selected) })
	return p
}

// alignTitles puts the tabs' titles at the left. libadwaita centres them: the label is as wide
// as it asks to be, so it asks for the whole tab.
func alignTitles(w gtk.Widgetter) {
	for w != nil {
		base := gtk.BaseWidget(w)
		if base.TypeFromInstance().Name() == "AdwFadingLabel" {
			base.SetObjectProperty("align", float32(0))
			if l, ok := base.FirstChild().(*gtk.Label); ok {
				l.SetXAlign(0)
				l.SetWidthChars(300) // it fades where it is cut
			}
		}
		alignTitles(base.FirstChild())
		w = base.NextSibling()
	}
}

// buttons are those at the end of the tab bar. They are for this pane, the shortcuts they
// show for the active one.
func (p *pane) buttons() gtk.Widgetter {
	w := p.win
	menu := func(items ...any) *gtk.Popover {
		box, pop := vbox(0, "split-menu"), gtk.NewPopover()
		for _, it := range items {
			if it == nil {
				box.Append(separator())
				continue
			}
			b := it.(*gtk.Button)
			b.ConnectClicked(func() { pop.Popdown() })
			box.Append(b)
		}
		pop.SetChild(box)
		pop.ConnectClosed(p.refocus)
		return pop
	}
	item := func(icon, text, action string, f func()) *gtk.Button {
		line := hbox(10)
		line.Append(gtk.NewImageFromIconName(icon))
		name := label(text)
		name.SetHExpand(true)
		line.Append(name)
		if keys := appKeys[action]; len(keys) > 0 {
			key, mods, _ := gtk.AcceleratorParse(keys[0])
			l := label(strings.Replace(gtk.AcceleratorGetLabel(key, mods), "Shift+Ctrl", "Ctrl+Shift", 1), "dim-label", "caption")
			l.SetMarginStart(18)
			line.Append(l)
		}
		b := gtk.NewButton()
		b.AddCSSClass("flat")
		b.SetChild(line)
		b.ConnectClicked(func() { w.activate(p); f() })
		return b
	}
	plus := adw.NewSplitButton()
	plus.SetIconName("ct-add-symbolic")
	plus.AddCSSClass("flat")
	plus.SetTooltipText("New tab: new or earlier session (Ctrl+Shift+O)")
	plus.ConnectClicked(func() { w.activate(p); w.launchTab() })
	plus.SetPopover(menu(
		item("ct-add-symbolic", "New Session Here", "win.new-here", w.newHere),
		item("document-open-recent-symbolic", "Open a Session…", "win.launch", w.launchTab)))

	remove := item("window-close-symbolic", "Remove This Pane", "win.remove-pane", func() { w.unsplit(p) })
	remove.SetTooltipText("Its tabs move to the next pane")
	pop := menu(
		item("ct-split-left-symbolic", "Split Left", "win.split-left", func() { w.launchSplit(gtk.OrientationHorizontal, true) }),
		item("ct-split-right-symbolic", "Split Right", "win.split-right", func() { w.launchSplit(gtk.OrientationHorizontal, false) }),
		item("ct-split-down-symbolic", "Split Down", "win.split-down", func() { w.launchSplit(gtk.OrientationVertical, false) }),
		nil, remove)
	pop.ConnectShow(func() { remove.SetSensitive(len(w.layout.panes()) > 1) })
	split := gtk.NewMenuButton()
	split.SetIconName("ct-split-symbolic")
	split.AddCSSClass("flat")
	split.SetTooltipText("Split this pane, or remove it")
	split.SetPopover(pop)
	box := hbox(0)
	box.Append(plus)
	box.Append(split)
	return box
}

func (p *pane) current() *Conversation { return p.win.app.conversation(p.view.SelectedPage()) }

func (p *pane) conversations() []*Conversation {
	var out []*Conversation
	for i := range p.view.NPages() {
		if c := p.win.app.conversation(p.view.NthPage(i)); c != nil {
			out = append(out, c)
		}
	}
	return out
}

func (p *pane) focus() {
	if c := p.current(); c != nil && !p.gone {
		c.Focus()
	}
}

// refocus gives the focus back after a menu, unless that opened a dialog.
func (p *pane) refocus() {
	glib.TimeoutAdd(50, func() bool {
		if !p.gone && p.win.active == p && p.win.VisibleDialog() == nil {
			p.focus()
		}
		return false
	})
}

// add opens a conversation in a tab, after the current one if after.
func (p *pane) add(c *Conversation, after bool) *adw.TabPage {
	p.win.app.byTab[glib.InternObject(c.Box).Native()] = c
	at := p.view.NPages()
	if s := p.view.SelectedPage(); after && s != nil {
		at = p.view.PagePosition(s) + 1
	}
	return p.view.Insert(c, at)
}

func (p *pane) restore(t tabState) {
	c := NewConversation(t.ID, t.Cwd, t.Account, t.Model, claude.FindTranscript(t.ID) != "")
	c.S.Title, c.S.Mode = t.Title, t.Mode
	c.bar.update()
	p.add(c, false)
}

// adopt makes this the pane a conversation reports to.
func (p *pane) adopt(c *Conversation) {
	c.pane = p
	c.OnChange = func() {
		if c.pane != nil { // (nil while its tab is dragged)
			c.pane.update(c)
		}
	}
	c.OnAttention = func(what string) { p.win.app.attention(c, what) }
	p.update(c)
}

// selected is called when another tab shows.
func (p *pane) selected() {
	c := p.current()
	if c == nil || p.gone || p.win.closing {
		return
	}
	c.Open()
	if p == p.win.active {
		c.Focus()
	}
	p.win.seen()
	p.update(c)
}

// dropIfEmpty removes the pane once its last tab has gone, and its window if that was the
// last pane and there are other windows.
func (p *pane) dropIfEmpty() {
	w := p.win
	if p.gone || w.closing || p.view.NPages() > 0 {
		return
	}
	if p.view.IsTransferringPage() { // it is being dragged, and could get lost: look again later
		glib.TimeoutAdd(300, func() bool { p.dropIfEmpty(); return false })
		return
	}
	w.remove(p)
	if w.layout == nil && w.project == nil && len(w.app.windows) > 1 {
		w.Close()
	}
}

func (p *pane) closePage(page *adw.TabPage) {
	c := p.win.app.conversation(page)
	finish := func(yes bool) {
		if yes && c != nil {
			p.win.drop(c)
		}
		p.view.ClosePageFinish(page, yes)
	}
	if c != nil && c.Working() {
		p.win.confirm("Close this tab?", "Claude is still working here. You can open the session again later.", finish)
		return
	}
	finish(true)
}
