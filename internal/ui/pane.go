package ui

import (
	"cmp"
	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"claude-terminus/internal/claude"
)

// tab is what can be in a pane: a conversation or a file.
type tab interface {
	gtk.Widgetter
	Focus()
	Label() string
	folder() string
	enter(p *pane) // it is in this pane now
	leave()
	in() *pane // nil while it is dragged
	state() tabState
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
	return tabState{Key: c.tabKey, Computer: on, ID: c.S.ID, Cwd: c.S.Cwd, Account: c.Account, Model: c.Model(), Mode: c.S.Mode, Title: c.S.Title, Icon: c.icon, AutoIcon: c.autoIcon, NoIcon: c.noIcon, IconFor: c.iconSession, Messages: c.messagesOnly, Draft: c.unsent(), Pictures: savePictures(c.images),
		Color: c.S.Color, Effort: c.effort, NoThink: c.S.NoThinking, Dirs: c.dirs, Fork: c.fork, At: c.at}
}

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
		{{"Reload Session", "win.reload-session"}, {"Rename…", "win.rename-tab"}, {"Set Icon…", "win.tab-icon"}, {"Only Messages", "win.only-messages"}, {"Move Session to Folder…", "win.move-session"}, {"Move Session to Computer…", "win.move-away"}, {"Copy Session ID", "win.copy-id"}, {"Open Folder", "win.open-folder"}},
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
	p.view.SetShortcuts(adw.TabViewShortcutNone) // ours are in prefs.go
	windows := gio.NewMenu()
	p.view.SetMenuModel(tabMenu(windows))
	p.view.SetVExpand(true)
	p.bar.SetView(p.view)
	p.bar.SetAutohide(false)
	p.bar.SetExpandTabs(true) // long titles fit
	p.bar.SetEndActionWidget(p.buttons())
	p.takeTasks()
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
	click := gtk.NewGestureClick()
	click.SetPropagationPhase(gtk.PhaseCapture)
	click.ConnectPressed(func(int, float64, float64) { idle(p.focus) })
	control(p.bar, click)

	p.view.ConnectClosePage(func(page *adw.TabPage) bool { p.closePage(page); return true })
	p.view.ConnectSetupMenu(func(page *adw.TabPage) {
		if page != nil { // the menu's actions are for the current tab (nil: the menu closes)
			p.view.SetSelectedPage(page)
			w.activate(p)
			w.fillWindows(windows)
			w.showMessagesOnly()
		} else {
			p.refocus()
		}
	})
	// A tab dropped on a conversation goes into that pane. It cannot be taken here: it is in
	// no view now, and libadwaita asks for a window for it next.
	drop := gtk.NewDropTarget(adw.GTypeTabPage, gdk.ActionMove)
	drop.ConnectDrop(func(*glib.Value, float64, float64) bool {
		w.app.droppedOn(func() *pane { return p })
		return true
	})
	control(p.view, drop)
	p.carry()
	w.takeTab(p, func() *pane { return p })
	p.view.ConnectCreateWindow(func() *adw.TabView {
		var to *pane
		if into := w.app.dropOn; into != nil {
			to = into()
		}
		w.app.dropOn = nil
		if to != nil && !to.gone && !to.win.closing {
			idle(func() {
				if t := w.app.tab(to.came); !to.gone && t != nil && t.in() == to {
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
		if t := w.app.tab(page); t != nil {
			t.enter(p)
		}
		idle(func() {
			if !p.gone {
				alignTitles(p.bar.FirstChild())
			}
		})
		w.app.Save()
	})
	p.view.ConnectPageDetached(func(page *adw.TabPage, _ int) {
		p.came = nil
		if t := w.app.tab(page); t != nil && t.in() == p {
			t.leave()
		}
		w.app.Save()
		idle(p.dropIfEmpty)
	})
	p.view.NotifyProperty("is-transferring-page", func() {
		if p.view.IsTransferringPage() {
			w.app.animateDrag()
		}
	})
	p.view.ConnectPageReordered(func(*adw.TabPage, int) { w.app.Save() })
	p.view.NotifyProperty("selected-page", func() { idle(p.selected) })
	return p
}

// transferring says that a tab is being dragged.
func (a *App) transferring() bool {
	for _, w := range a.windows {
		for _, p := range w.layout.panes() {
			if p.view.IsTransferringPage() {
				return true
			}
		}
	}
	return false
}

// animateDrag turns animations on while a tab is dragged, also where the desktop has none.
// Without them, libadwaita takes the placeholder out of a tab bar at the moment the pointer
// leaves it, and GTK, which is just going from that widget to the next, crashes
// (gtk_synthesize_crossing_events, GTK 4.22 and libadwaita 1.9).
func (a *App) animateDrag() {
	if a.dragging {
		return
	}
	a.dragging = true
	settings := gtk.SettingsGetDefault()
	settings.SetObjectProperty("gtk-enable-animations", true)
	after(1000, func() bool {
		if a.transferring() {
			return true
		}
		a.dragging = false
		settings.ResetProperty("gtk-enable-animations") // as the desktop has it
		return false
	})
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

// add opens a tab, after the current one if after.
func (p *pane) add(t tab, after bool) *adw.TabPage {
	p.win.app.byTab[glib.InternObject(t).Native()] = t
	at := p.view.NPages()
	if s := p.view.SelectedPage(); after && s != nil {
		at = p.view.PagePosition(s) + 1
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
	c.S.Title, c.S.Color = t.Title, t.Color
	c.effort, c.dirs, c.fork, c.at = t.Effort, t.Dirs, t.Fork, t.At
	c.S.NoThinking = t.NoThink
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
	c.pane, c.home = p, nil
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
	if p.view.IsTransferringPage() { // it is being dragged, and could get lost: look again later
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
		}
		p.view.ClosePageFinish(page, yes)
	}
	if c != nil && c.Working() && c.computer == nil && !p.win.app.sync.quiet {
		p.win.confirm("Close this tab?", "Claude is still working here. You can open the session again later.", finish)
		return
	}
	finish(true)
}
