package ui

import (
	"cmp"
	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"terminus/internal/claude"
)

// tab is what can be in a pane: a conversation or a file.
type tab interface {
	gtk.Widgetter
	Focus()
	Label() string
	folder() string
	enter(p *pane) // it is in this pane now
	leave()
	in() *pane // nil while it goes to another
	state() tabState
	inGroup() *tabGroup // nil: in none
	setGroup(g *tabGroup)
}

// folder is "" for a session of another computer: the folder is there.
func (c *Conversation) folder() string { return c.filesFrom() }
func (c *Conversation) in() *pane      { return c.pane }
func (c *Conversation) leave()         { c.pane = nil }
func (c *Conversation) state() tabState {
	on := ""
	if c.computer != nil {
		on = c.computer.id()
	}
	return tabState{Key: c.tabKey, Group: c.groupID(), Computer: on, ID: c.S.ID, Cwd: c.S.Cwd, Account: c.Account, Model: c.Model(), Mode: c.S.Mode, Title: c.S.Title, Icon: c.icon, AutoIcon: c.autoIcon, NoIcon: c.noIcon, IconFor: c.iconSession, Messages: c.messagesOnly, Draft: c.unsent(), Pictures: savePictures(c.images),
		Color: c.S.Color, Effort: c.effort, NoThink: c.S.NoThinking, Dirs: c.dirs, Fork: c.fork, At: c.at, Side: c.sideState()}
}

// pane is a part of the window with tabs of its own.
type pane struct {
	*gtk.Box
	win  *Window
	view *adw.TabView
	bar  *tabStrip
	gone bool
}

// fullMenu is the menu of the current tab: what is used most at the top, the rest in menus of
// its own. It has only what the tab can do.
func (w *Window) fullMenu() *gio.Menu {
	menu := gio.NewMenu()
	c := w.current()
	if c != nil {
		child := "New Child Session"
		if c.parent() != nil {
			child = "New Sibling Session"
		}
		menu.AppendSection("", menuOf(child, "win.new-child", "Side Session with This History", "win.new-side"))
	}
	if c != nil {
		menu.AppendSection("", menuOf("Rename…", "win.rename-tab", "Set Icon…", "win.tab-icon", "Show Tool Calls", "win.tool-calls"))
	}

	more, move := gio.NewMenu(), gio.NewMenu()
	w.addGroupMenu(more)
	if panes := len(w.layout.panes()); panes > 1 {
		move.AppendSection("", menuOf("Other Pane", "win.tab-to-other"))
	} else if w.active.view.NPages() > 1 {
		move.AppendSection("", menuOf("New Pane", "win.tab-to-other"))
	}
	windows := gio.NewMenu()
	w.fillWindows(windows)
	move.AppendSection("", windows)
	if c != nil {
		move.AppendSection("", menuOf("Another Folder…", "win.move-session", "Another Computer…", "win.move-away"))
	}
	more.AppendSubmenu("Move to", move)
	if c != nil {
		more.AppendSubmenu("Session", menuOf("Reload", "win.reload-session", "Open Folder", "win.open-folder", "Copy ID", "win.copy-id"))
	} else {
		more.Append("Open Folder", "win.open-folder")
	}
	menu.AppendSection("", more)
	menu.AppendSection("", menuOf("Close", "win.close-tab"))
	return menu
}

// menuOf has items, each a name and its action.
func menuOf(items ...string) *gio.Menu {
	m := gio.NewMenu()
	for i := 0; i+1 < len(items); i += 2 {
		m.Append(items[i], items[i+1])
	}
	return m
}

func (w *Window) newPane() *pane {
	p := &pane{Box: vbox(0, "group"), win: w, view: adw.NewTabView()}
	p.view.SetShortcuts(adw.TabViewShortcutNone) // ours are in prefs.go
	p.view.SetVExpand(true)
	p.bar = newTabStrip(p, p.buttons())
	p.SetSizeRequest(200, 120)
	p.Append(p.bar)
	p.Append(p.view)
	// A pane without tabs closes by itself; should one stay empty, it has a button for that.
	empty := adw.NewStatusPage()
	empty.SetTitle("No Tabs Here")
	closeBtn := gtk.NewButtonWithLabel("Close Pane")
	closeBtn.SetHAlign(gtk.AlignCenter)
	closeBtn.AddCSSClass("pill")
	closeBtn.ConnectClicked(func() {
		if !p.gone && p.view.NPages() == 0 {
			w.remove(p)
		}
	})
	empty.SetChild(closeBtn)
	empty.SetVExpand(true)
	empty.SetVisible(false)
	p.Append(empty)
	p.view.NotifyProperty("n-pages", func() {
		none := p.view.NPages() == 0
		empty.SetVisible(none)
		p.view.SetVisible(!none)
	})

	focus := gtk.NewEventControllerFocus()
	focus.ConnectEnter(func() { w.activate(p) })
	control(p, focus)

	p.view.ConnectClosePage(func(page *adw.TabPage) bool { p.closePage(page); return true })
	w.takeTab(p.view, func() *pane { return p })
	p.view.ConnectPageAttached(func(page *adw.TabPage, _ int) {
		if t := w.app.tab(page); t != nil {
			t.enter(p)
			p.joinNext(page)
		}
		p.bar.later()
		w.app.Save()
	})
	p.view.ConnectPageDetached(func(page *adw.TabPage, _ int) {
		p.bar.later()
		if t := w.app.tab(page); t != nil && t.in() == p {
			t.leave()
		}
		w.app.Save()
		idle(p.dropIfEmpty)
	})
	p.view.ConnectPageReordered(func(*adw.TabPage, int) { p.bar.later(); w.app.Save() })
	p.view.NotifyProperty("selected-page", func() {
		p.bar.show = true
		p.bar.later()
		idle(p.selected)
	})
	return p
}

// transferring says that a tab is being dragged.
func (a *App) transferring() bool { return a.carried != nil }

// tabMenu shows the menu of a tab, at x in the row of tabs.
func (p *pane) tabMenu(t *stripTab, x float64) {
	w := p.win
	p.view.SetSelectedPage(t.page) // the menu's actions are for the current tab
	w.activate(p)
	w.showToolCalls()
	pop := gtk.NewPopoverMenuFromModel(w.fullMenu())
	pop.SetHasArrow(false)
	pop.SetHAlign(gtk.AlignStart)
	pop.SetParent(p.bar)
	at := gdk.NewRectangle(int(x-p.bar.scroll.HAdjustment().Value()), p.bar.Height()-4, 1, 1)
	pop.SetPointingTo(&at)
	pop.ConnectClosed(func() {
		after(200, func() bool { pop.Unparent(); return false }) // once the action has run
		p.refocus()
	})
	pop.Popup()
}

// buttons are those at the end of the tab bar. They are for this pane, the shortcuts they
// show for the active one.
func (p *pane) buttons() gtk.Widgetter {
	w := p.win
	var fresh []func() // the keys can change in the Preferences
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
		pop.ConnectShow(func() {
			for _, f := range fresh {
				f()
			}
		})
		return pop
	}
	item := func(icon, text, action string, f func()) *gtk.Button {
		line := hbox(10)
		line.Append(gtk.NewImageFromIconName(icon))
		name := label(text)
		name.SetHExpand(true)
		line.Append(name)
		if action != "" {
			l := label("", "dim-label", "caption")
			l.SetMarginStart(18)
			line.Append(l)
			fresh = append(fresh, func() { l.SetText(w.app.keyLabel(action)) })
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
	keyTip(plus, "New tab: new or earlier session", "win.launch")
	plus.ConnectClicked(func() { w.activate(p); w.launchTab() })
	items := []any{item("ct-add-symbolic", "New Session Here", "win.new-here", w.newHere),
		item("document-open-recent-symbolic", "Open a Session…", "win.launch", w.launchTab)}
	list := item("checkbox-checked-symbolic", "To Do", "win.todo", w.openTodo)
	plusMenu := menu(append(items, nil, list)...)
	plusMenu.ConnectShow(func() {
		on := w.todoList() != nil
		list.SetVisible(on)
		gtk.BaseWidget(list.PrevSibling()).SetVisible(on)
	})
	plus.SetPopover(plusMenu)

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

func (p *pane) tab() tab { return p.win.app.tab(p.view.SelectedPage()) }

func (p *pane) tabs() []tab {
	var out []tab
	for i := range p.view.NPages() {
		if t := p.win.app.tab(p.view.NthPage(i)); t != nil {
			out = append(out, t)
		}
	}
	return out
}

func (p *pane) conversations() []*Conversation {
	var out []*Conversation
	for _, t := range p.tabs() {
		if c, ok := t.(*Conversation); ok {
			out = append(out, c)
		}
	}
	return out
}

func (p *pane) focus() {
	if t := p.tab(); t != nil && !p.gone {
		t.Focus()
	}
}

// refocus gives the focus back after a menu, unless that opened a dialog.
func (p *pane) refocus() {
	after(50, func() bool {
		if !p.gone && p.win.active == p && p.win.VisibleDialog() == nil {
			p.focus()
		}
		return false
	})
}

// add opens a tab, after the current one if after. A file joins the group of the session it was opened
// from. A session is not a child of the one that shows: it goes after that one's group.
func (p *pane) add(t tab, after bool) *adw.TabPage {
	p.win.app.byTab[glib.InternObject(t).Native()] = t
	at := p.view.NPages()
	if s := p.view.SelectedPage(); after && s != nil {
		at = p.view.PagePosition(s) + 1
		if g := groupOf(p.win.app.tab(s)); g != nil && t.inGroup() == nil {
			if _, ok := t.(*Conversation); ok {
				at = p.lastOf(g) + 1
			} else {
				t.setGroup(g)
			}
		}
	}
	return p.view.Insert(t, at)
}

func (p *pane) restore(t tabState) { p.restoreAt(t, -1) }

// restoreAt opens a tab from its state at this place (-1: at the end). It is its page, if any.
func (p *pane) restoreAt(t tabState, at int) *adw.TabPage {
	if t.Todo { // the To Do tab, before it was a sidebar
		p.win.todoWanted = true
		return nil
	}
	if t.File != "" {
		if f := newFileView(t.File, t.Cwd); f != nil {
			f.key = cmp.Or(t.Key, f.key)
			f.setGroup(p.win.app.group(t.Group))
			return p.put(f, at)
		}
		return nil
	}
	var on *computer
	if t.Computer != "" {
		if on = p.win.app.computer(t.Computer); on == nil { // removed
			return nil
		}
	}
	c := NewConversation(t.ID, t.Cwd, t.Account, t.Model, on == nil && claude.FindTranscript(t.ID) != "")
	if on != nil {
		c.elsewhere(on)
	}
	c.icon, c.autoIcon, c.noIcon, c.iconSession = t.Icon, t.AutoIcon, t.NoIcon, t.IconFor
	c.onlyMessages(t.Messages)
	c.tabKey = cmp.Or(t.Key, c.tabKey)
	c.setGroup(p.win.app.group(t.Group))
	c.S.Title, c.S.Color = t.Title, t.Color
	c.effort, c.dirs, c.fork, c.at = t.Effort, t.Dirs, t.Fork, t.At
	c.S.NoThinking = t.NoThink
	if t.Side != nil {
		side := *t.Side
		c.side = &side
	}
	c.showColor()
	if t.Mode != "" {
		c.S.Mode = t.Mode
	}
	c.bar.update()
	if t.Draft != "" {
		c.setPrompt(t.Draft, true)
	}
	if c.images = loadPictures(t.Pictures); len(c.images) > 0 {
		c.showImages()
	}
	return p.put(c, at)
}

// put adds a tab at this place (-1, or past the end: at the end).
func (p *pane) put(t tab, at int) *adw.TabPage {
	if at < 0 || at > p.view.NPages() {
		return p.add(t, false)
	}
	p.win.app.byTab[glib.InternObject(t).Native()] = t
	return p.view.Insert(t, at)
}

// enter makes p the pane that the conversation is in and reports to.
func (c *Conversation) enter(p *pane) {
	c.pane = p
	c.OnChange = func() {
		if c.pane != nil { // (nil while its tab goes to another)
			c.pane.update(c)
		}
	}
	c.OnAttention = func() { p.win.app.attention(c) }
	p.update(c)
}

// selected is called when another tab shows.
func (p *pane) selected() {
	t := p.tab()
	if t == nil || p.gone || p.win.closing {
		return
	}
	c, _ := t.(*Conversation)
	if c != nil {
		c.Open()
	}
	if p == p.win.active {
		// The focus went to the first text in the tab, which selects it: a click on a link
		// in it would only end that.
		if l, ok := p.win.Focus().(*gtk.Label); ok {
			l.SelectRegion(0, 0)
		}
		t.Focus()
		p.win.showTitle()
	}
	p.win.seen()
	if c != nil {
		p.update(c)
	}
	p.win.app.Save()
}

// dropIfEmpty removes the pane once its last tab has gone, and its window if that was the
// last pane and there are other windows.
func (p *pane) dropIfEmpty() {
	w := p.win
	if p.gone || w.closing || p.view.NPages() > 0 {
		return
	}
	if p.view.IsTransferringPage() { // look again later
		after(300, func() bool { p.dropIfEmpty(); return false })
		return
	}
	w.remove(p)
	if w.layout == nil && w.project == nil && len(w.app.windows) > 1 {
		w.Close()
	}
}

func (p *pane) closePage(page *adw.TabPage) {
	t := p.win.app.tab(page)
	c, _ := t.(*Conversation)
	finish := func(yes bool) {
		if yes && t != nil {
			if c == nil || !c.moved && !c.replaced {
				p.win.app.closedTab(t, p.view.PagePosition(page))
			}
			if f, ok := t.(*fileView); ok && page.Selected() && f.from != nil && f.from.pane == p {
				p.view.SetSelectedPage(p.view.Page(f.from)) // back to where it was opened
			}
			p.win.drop(t)
			if c != nil && !c.moved && !c.replaced && !p.win.app.sync.quiet { // (where it was closed sees to it)
				p.win.endTree(c, p.win.app.waits[len(p.win.app.waits)-1])
			}
		}
		p.view.ClosePageFinish(page, yes)
	}
	if c != nil && c.Working() && c.computer == nil && !p.win.app.sync.quiet {
		p.win.confirm("Close this tab?", "The session is still working. You can open the session again later.", finish)
		return
	}
	finish(true)
}
