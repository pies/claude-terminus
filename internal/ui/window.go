package ui

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	glibv2 "github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"terminus/internal/claude"
	"terminus/internal/project"
	"terminus/internal/server"
)

// Window has one or more panes with conversations in tabs.
type Window struct {
	tools       *tools            // To Do, Inbox and Agent, around the panes
	feedBtn     *gtk.Button       // Inbox's icon in the edge bar
	agent       *agentView        // the agent it shows, if any
	runs        *runningView      // the sessions that run on this computer
	callsAction *gio.SimpleAction // the tab menu's Show Tool Calls
	*adw.ApplicationWindow
	id         string // for the tab menu
	toasts     *adw.ToastOverlay
	bugBar     *bugBar
	app        *App
	root       *adw.Bin
	layout     *node // nil without any tab
	active     *pane // the one with the focus, or that had it last
	title      *adw.WindowTitle
	project    *project.Project // nil: a window without a name
	projectBtn *gtk.MenuButton
	usageBtn   *gtk.MenuButton
	vaultBtn   *gtk.MenuButton
	bell       *noticesBell
	todoBtn    *gtk.Button
	updateBtn  *gtk.Button
	serverBtn  *gtk.MenuButton // the server is older than the app
	claudeBtn  *gtk.Button     // updates Claude Code
	vaultBar   *vaultBar
	stack      *gtk.Stack // the panes, or a page that says there are none
	closing    bool
	force      bool
	closeWaits bool // closes once nothing runs
	// To Do (todoside.go)
	todo       *todoView  // nil until it is first shown
	todoName   *gtk.Label // To Do's name in its header
	todoWanted bool       // a To Do tab came back from before it was a sidebar
}

func (a *App) newWindow() *Window {
	w := &Window{ApplicationWindow: adw.NewApplicationWindow(&a.Application.Application), app: a, id: newID(),
		root: adw.NewBin(), title: adw.NewWindowTitle("Terminus", ""), stack: gtk.NewStack()}
	a.windows = append(a.windows, w)
	// The shell extension puts a window back where it was once it knows which one it is: tell
	// it as soon as the window is on the screen, also when nothing else changes.
	w.ConnectMap(a.publish)
	w.SetTitle("Terminus")
	w.SetDefaultSize(1200, 850)

	header := adw.NewHeaderBar()
	header.SetTitleWidget(w.title)
	w.projectBtn = w.newProjectButton()
	w.showProject()
	header.PackStart(w.projectBtn)
	header.PackEnd(w.mainMenu())
	w.usageBtn = w.newUsageButton()
	header.PackEnd(w.usageBtn)
	w.vaultBtn = w.newVaultButton()
	header.PackEnd(w.vaultBtn)
	w.bell = w.newNoticesBell()
	header.PackEnd(w.bell)
	w.updateBtn = gtk.NewButtonWithLabel("Restart to Update")
	w.updateBtn.SetTooltipText("There is a newer version of Terminus. Every window and tab comes back")
	w.updateBtn.SetVisible(a.newer)
	w.updateBtn.ConnectClicked(w.update)
	header.PackEnd(w.updateBtn)
	w.serverBtn = w.newServerButton()
	header.PackEnd(w.serverBtn)
	w.claudeBtn = w.newClaudeButton()
	header.PackEnd(w.claudeBtn)
	idle(a.showClaudeUpdate)
	empty := adw.NewStatusPage()
	empty.SetTitle("No Session Open")
	open := gtk.NewButtonWithLabel("Open a Session…")
	open.SetHAlign(gtk.AlignCenter)
	open.SetCSSClasses([]string{"pill", "suggested-action"})
	open.ConnectClicked(w.launchTab)
	empty.SetChild(open)
	w.stack.AddNamed(empty, "empty")
	w.takeTab(empty, w.firstPane)
	w.stack.AddNamed(w.root, "tabs")
	content := adw.NewToolbarView()
	content.AddTopBar(header)
	w.vaultBar = newVaultBar(w)
	content.AddTopBar(w.vaultBar)
	w.bugBar = newBugBar(w)
	content.AddTopBar(w.bugBar)
	w.toasts = adw.NewToastOverlay()
	w.tools = newTools(w, w.stack)
	w.newToolWindows()
	w.toasts.SetChild(newCopiedNote(w, w.tools.root))
	clearSpanOnPress(w)
	content.SetContent(w.toasts)
	w.SetContent(content)
	w.actions()

	w.NotifyProperty("is-active", func() {
		if w.IsActive() {
			w.seen()
			a.Save() // which one it is comes back after a restart
		}
		a.present()
	})
	w.ConnectCloseRequest(w.closeRequest)
	return w
}

func (w *Window) mainMenu() *gtk.MenuButton {
	menu := gio.NewMenu()
	for _, section := range [][][2]string{
		{{"New Window", "app.new-window"}, {"All Sessions…", "win.all-sessions"}, {"Projects…", "win.projects"}},
		{{"Preferences", "app.preferences"}, {"Keyboard Shortcuts", "app.shortcuts"}, {"What's New", "app.whats-new"}, {"Check Setup…", "app.check-setup"}, {"Report a Problem…", "app.report-bug"}, {"Quit", "app.quit"}},
	} {
		part := gio.NewMenu()
		for _, item := range section {
			part.Append(item[0], item[1])
		}
		menu.AppendSection("", part)
	}
	b := gtk.NewMenuButton()
	b.SetIconName("open-menu-symbolic")
	b.SetMenuModel(menu)
	b.SetPrimary(true)
	b.SetTooltipText("Main menu")
	b.Popover().ConnectClosed(w.refocus)
	return b
}

// refocus gives the focus back to the prompt after a menu or dialog.
func (w *Window) refocus() {
	if w.active != nil {
		w.active.refocus()
	}
}

func (a *App) conversation(page *adw.TabPage) *Conversation {
	if page == nil {
		return nil
	}
	c, _ := a.tab(page).(*Conversation)
	return c
}

func (a *App) tab(page *adw.TabPage) tab {
	if page == nil {
		return nil
	}
	return a.byTab[glib.InternObject(page.Child()).Native()]
}

// tab is what the active pane shows, nil without any.
func (w *Window) tab() tab {
	if w.active == nil {
		return nil
	}
	return w.active.tab()
}

// current is the conversation that the active pane shows, nil if it is something else.
func (w *Window) current() *Conversation {
	if w.active == nil {
		return nil
	}
	return w.active.current()
}

// windowOf is the window that a widget is in.
func windowOf(of gtk.Widgetter) *Window {
	root := gtk.BaseWidget(of).Root()
	if root != nil && theApp != nil {
		for _, w := range theApp.windows {
			if glib.InternObject(w).Native() == glib.InternObject(root).Native() {
				return w
			}
		}
	}
	return nil
}

func (w *Window) tabs() []tab {
	var out []tab
	for _, p := range w.layout.panes() {
		out = append(out, p.tabs()...)
	}
	return out
}

func (w *Window) conversations() []*Conversation {
	var out []*Conversation
	for _, p := range w.layout.panes() {
		out = append(out, p.conversations()...)
	}
	return out
}

// activate makes a pane the one that new tabs open in and that the shortcuts are for.
func (w *Window) activate(p *pane) {
	if p.gone || w.closing {
		return
	}
	if w.active != p {
		w.active = p
		w.app.Save()
	}
	w.mark()
	w.seen()
	w.showTitle()
}

// mark shows which pane is active.
func (w *Window) mark() {
	panes := w.layout.panes()
	for _, p := range panes {
		p.RemoveCSSClass("current")
		p.RemoveCSSClass("active")
		if p == w.active {
			p.AddCSSClass("current")
			if len(panes) > 1 {
				p.AddCSSClass("active")
			}
		}
	}
}

func (w *Window) showTitle() {
	if w.todo != nil {
		w.todo.redraw() // it marks the task of the tab that shows
	}
	title, folder := "Terminus", ""
	if t := w.tab(); t != nil {
		title, folder = t.Label(), claude.ShortPath(t.folder())
		if c, ok := t.(*Conversation); ok {
			folder = c.place()
		}
	}
	w.title.SetTitle(title)
	w.title.SetSubtitle(folder)
	if w.project != nil {
		title = w.project.Label() + " — " + title
	}
	w.SetTitle(title)
	w.app.publish()
	w.showUsage()
}

func (w *Window) actions() {
	add := func(name string, f func()) {
		act := gio.NewSimpleAction(name, nil)
		act.ConnectActivate(func(*glibv2.Variant) { f() })
		w.AddAction(act)
	}
	add("new-here", w.newHere)
	add("reopen-tab", w.reopen)
	add("launch", w.launchTab)
	add("all-sessions", func() {
		if w.VisibleDialog() == nil {
			w.overview()
		}
	})
	add("projects", func() {
		if w.VisibleDialog() == nil {
			w.manageProjects()
		}
	})
	add("split-left", func() { w.launchSplit(gtk.OrientationHorizontal, true) })
	add("split-right", func() { w.launchSplit(gtk.OrientationHorizontal, false) })
	add("split-down", func() { w.launchSplit(gtk.OrientationVertical, false) })
	for name, d := range map[string][2]float64{"left": {-1, 0}, "right": {1, 0}, "up": {0, -1}, "down": {0, 1}} {
		add("focus-"+name, func() {
			if p := w.neighbour(d[0], d[1]); p != nil {
				p.focus()
			}
		})
		add("swap-"+name, func() { w.swap(d[0], d[1]) })
	}
	// The rest is for the active pane.
	withPane := func(name string, f func(p *pane)) {
		add(name, func() {
			if w.active != nil {
				f(w.active)
			}
		})
	}
	withPane("remove-pane", w.unsplit)
	withPane("tab-to-other", func(*pane) { w.tabToOther() })
	withPane("send-tab-prev", func(*pane) { w.sendTab(-1) })
	withPane("send-tab-next", func(*pane) { w.sendTab(1) })
	withPane("close-tab", func(p *pane) {
		if d := w.VisibleDialog(); d != nil { // a picture, or Preferences: that is on top
			d.Close()
			return
		}
		if page := p.view.SelectedPage(); page != nil {
			p.view.ClosePage(page)
		}
	})
	withPane("next-tab", func(p *pane) { p.step(1) })
	withPane("prev-tab", func(p *pane) { p.step(-1) })
	withPane("tab-left", func(p *pane) { p.move(-1) })
	withPane("tab-right", func(p *pane) { p.move(1) })
	for n := 1; n <= 9; n++ {
		withPane(fmt.Sprintf("tab-%d", n), func(p *pane) {
			if pages := p.open(); n <= len(pages) {
				p.view.SetSelectedPage(pages[n-1])
			}
		})
	}
	withTab := func(name string, f func(c *Conversation)) {
		add(name, func() {
			if c := w.current(); c != nil {
				f(c)
			}
		})
	}
	move := gio.NewSimpleAction("tab-to-window", glibv2.NewVariantType("s"))
	move.ConnectActivate(func(v *glibv2.Variant) { w.tabToWindow(v.String()) })
	w.AddAction(move)
	group := gio.NewSimpleAction("tab-to-group", glibv2.NewVariantType("s"))
	group.ConnectActivate(func(v *glibv2.Variant) { w.toGroup(v.String()) })
	w.AddAction(group)
	w.groupActions(add)
	add("todo", w.toggleTodo)
	add("search", func() {
		if w.todo != nil && (hasFocus(w.todo) || hasFocus(w.todo.bar)) {
			w.todo.startSearch()
			return
		}
		if f, ok := w.tab().(interface{ startSearch() }); ok {
			f.startSearch()
		}
	})
	withTab("reload-session", func(c *Conversation) {
		if w.VisibleDialog() == nil {
			c.askReload()
		}
	})
	withTab("new-child", (*Conversation).newChild)
	withTab("new-side", func(c *Conversation) { c.openSide("", "") })
	withTab("rename-tab", w.rename)
	withTab("tab-icon", w.tabIcon)
	withTab("move-session", w.moveSession)
	withTab("move-away", w.moveAway)
	calls := gio.NewSimpleActionStateful("tool-calls", nil, glibv2.NewVariantBoolean(true))
	calls.ConnectActivate(func(*glibv2.Variant) {
		if c := w.current(); c != nil {
			c.onlyMessages(!c.messagesOnly)
			c.Changed()
			w.showToolCalls()
		}
	})
	w.AddAction(calls)
	w.callsAction = calls
	withTab("copy-id", func(c *Conversation) { copyText(w, c.S.ID) })
	add("open-folder", func() {
		if c := w.current(); c != nil && c.notThere() {
			return
		}
		if t := w.tab(); t != nil {
			gtk.NewFileLauncher(gio.NewFileForPath(t.folder())).Launch(context.Background(), &w.ApplicationWindow.Window, nil)
		}
	})
}

// showToolCalls: the tab menu's Show Tool Calls is checked for the current tab, unless they are hidden.
func (w *Window) showToolCalls() {
	if a := w.callsAction; a != nil {
		c := w.current()
		a.SetEnabled(c != nil)
		a.SetState(glibv2.NewVariantBoolean(c == nil || !c.messagesOnly))
	}
}

// closedTab keeps a closed tab, so that Ctrl+Shift+T opens it again. A new session with
// nothing in it is not kept.
func (a *App) closedTab(t tab, at int) {
	s := t.state()
	if c, ok := t.(*Conversation); ok && c.computer == nil && claude.FindTranscript(c.S.ID) == "" && strings.TrimSpace(s.Draft) == "" {
		return
	}
	a.closedTabs = append(a.closedTabs, closedTab{s, at})
	if len(a.closedTabs) > 50 {
		a.closedTabs = a.closedTabs[1:]
	}
	a.Save()
}

// closedTab is a closed tab, and where it was in its pane.
type closedTab struct {
	tabState
	Pos int `json:"pos"`
}

// reopen opens the tab closed last again where it was, as a browser does.
func (w *Window) reopen() {
	p := w.active
	if p == nil {
		return
	}
	a := w.app
	for len(a.closedTabs) > 0 {
		t := a.closedTabs[len(a.closedTabs)-1]
		a.closedTabs = a.closedTabs[:len(a.closedTabs)-1]
		a.Save()
		if t.ID != "" && slices.Contains(a.openIDs(), t.ID) {
			if c := a.session(t.ID); c != nil {
				a.focus(c)
			}
			return
		}
		if page := p.restoreAt(t.tabState, t.Pos); page != nil {
			p.view.SetSelectedPage(page)
			return
		}
	}
}

// --- tabs ------------------------------------------------------------------------------

// placer puts a new conversation somewhere in the window.
type placer func(c *Conversation)

// inTab opens it in a tab of the active pane.
func (w *Window) inTab(c *Conversation) {
	p := w.firstPane()
	p.view.SetSelectedPage(p.add(c, true))
}

// inSplit opens it in a new pane next to p.
func (w *Window) inSplit(p *pane, o gtk.Orientation, before bool) placer {
	return func(c *Conversation) {
		if p == nil || p.gone {
			w.inTab(c)
			return
		}
		made := w.split(p, o, before)
		made.add(c, false)
		w.activate(made)
		idle(made.selected)
	}
}

// launchTab opens a session, or goes to an open tab.
func (w *Window) launchTab() { w.launch("Open a Session", w.inTab, true) }

// launchFirst is for a window that was just made: going to another one's tab would leave it empty.
func (w *Window) launchFirst() { w.launch("Open a Session", w.inTab, false) }

func (w *Window) launchSplit(o gtk.Orientation, before bool) {
	title := "Split Right"
	if before {
		title = "Split Left"
	} else if o == gtk.OrientationVertical {
		title = "Split Down"
	}
	w.launch(title, w.inSplit(w.active, o, before), false)
}

// OpenNew starts a session in a folder.
func (w *Window) OpenNew(cwd, account, model string) { w.openNew(cwd, account, model, w.inTab) }

func (w *Window) openNew(cwd, account, model string, place placer) {
	place(NewConversation(newID(), cwd, account, model, false))
}

// OpenSession goes to a session's tab, or opens it in one.
func (w *Window) OpenSession(i *claude.SessionInfo, account, model string) {
	w.openSession(i, account, model, w.inTab)
}

func (w *Window) openSession(i *claude.SessionInfo, account, model string, place placer) {
	if slices.Contains(w.app.openIDs(), i.ID) {
		if c := w.app.session(i.ID); c != nil {
			w.app.focus(c)
		}
		return
	}
	cwd := i.Cwd
	if !claude.IsDir(cwd) && !server.ChildFolder(cwd) { // (that one is made again)
		w.say("The folder is gone", fmt.Sprintf("This session was in %s.", claude.ShortPath(cwd)))
		return
	}
	c := NewConversation(i.ID, cwd, account, model, true)
	c.S.Title = i.DisplayTitle()
	place(c)
}

// openThere opens a session of another computer, or goes to its tab. With an empty id it is a new one.
func (w *Window) openThere(on *computer, id, cwd, title, account string, place placer) {
	if id == "" {
		id = newID()
	} else if c := w.app.session(id); c != nil && c.pane != nil {
		w.app.focus(c)
		return
	}
	c := NewConversation(id, cwd, account, "", false)
	c.elsewhere(on)
	c.S.Title = title
	place(c)
}

// newHere starts a session at once, in the project's folder (without a project, the current
// tab's), with the project's account or else the tab's.
func (w *Window) newHere() {
	cwd, account := claude.Home, w.Account()
	if c := w.current(); c != nil && w.project == nil {
		account = c.Account
	}
	if f := w.projectFolder(); f != "" {
		cwd = f
	} else if t := w.tab(); t != nil && claude.IsDir(t.folder()) {
		cwd = t.folder()
	}
	w.OpenNew(cwd, account, "")
}

// seen takes the marks off the current tab.
func (w *Window) seen() {
	if w.todoSeen() {
		w.todoBtn.RemoveCSSClass("todo-attention")
	}
	w.app.present()
	if c := w.current(); c != nil && w.IsActive() {
		w.active.view.SelectedPage().SetNeedsAttention(false)
		w.app.publish()
	}
}

// stateIcon says what a session is at, "" if nothing of note.
func stateIcon(s *claude.Session) string {
	switch {
	case s.State() == "waiting":
		return "dialog-question-symbolic"
	case s.State() == "error":
		return "dialog-error-symbolic"
	case len(s.Agents) > 0:
		return "system-users-symbolic"
	case slices.ContainsFunc(s.Background, func(t claude.Task) bool { return t.Kind == "monitor" }):
		return "view-reveal-symbolic"
	case len(s.Background) > 0:
		return "utilities-terminal-symbolic"
	}
	return ""
}

func (p *pane) update(c *Conversation) {
	page, s, w := p.view.Page(c), c.S, p.win
	w.app.publish()
	title := c.Label()
	if c.icon != "" && c.icon != project.Mascot {
		title = c.icon + " " + title
	}
	page.SetTitle(title)
	page.SetTooltip(c.place())
	icon := stateIcon(s)
	if icon == "" && c.icon == project.Mascot {
		icon = strings.TrimPrefix(c.icon, "icon:")
	}
	if icon == "" {
		page.SetIcon(nil)
	} else {
		page.SetIcon(gio.NewThemedIcon(icon))
	}
	page.SetLoading(s.State() == "working")
	if w.current() == c {
		w.showTitle()
	}
	w.app.Save()
}

func (w *Window) rename(c *Conversation) {
	entry := gtk.NewEntry()
	entry.SetText(c.S.Title)
	entry.SetActivatesDefault(true)
	d := adw.NewAlertDialog("Rename Session", "")
	d.SetExtraChild(entry)
	d.AddResponse("cancel", "Cancel")
	d.AddResponse("ok", "Rename")
	d.SetResponseAppearance("ok", adw.ResponseSuggested)
	d.SetDefaultResponse("ok")
	d.ConnectResponse(func(r string) {
		if text := entry.Text(); r == "ok" && text != "" {
			c.S.Rename(text)
		}
		c.Focus()
	})
	d.Present(w)
	entry.GrabFocus()
}

func (w *Window) tabIcon(c *Conversation) {
	group := adw.NewPreferencesGroup()
	group.SetMarginTop(6)
	group.SetMarginBottom(18)
	group.SetMarginStart(18)
	group.SetMarginEnd(18)
	group.Add(chooseIcon(c.icon, func(icon string) {
		c.icon, c.autoIcon, c.noIcon, c.iconSession = icon, false, icon == "", ""
		c.tellIcon()
		c.Changed()
		w.app.Save()
	}))
	auto := adw.NewActionRow()
	auto.SetTitle("Choose Automatically")
	auto.SetSubtitle("Terminus picks one that fits the tab's title, and again after /clear")
	d := adw.NewDialog()
	pick := gtk.NewButtonWithLabel("Choose")
	pick.SetVAlign(gtk.AlignCenter)
	pick.ConnectClicked(func() {
		c.autoIcon, c.noIcon, c.iconSession = true, false, ""
		c.tellIcon()
		w.app.checkIcons()
		d.Close()
	})
	auto.AddSuffix(pick)
	auto.SetActivatableWidget(pick)
	group.Add(auto)
	view := adw.NewToolbarView()
	view.AddTopBar(adw.NewHeaderBar())
	view.SetContent(group)
	d.SetTitle("Tab Icon")
	d.SetContentWidth(360)
	d.SetChild(view)
	d.ConnectClosed(w.refocus)
	d.Present(w)
}

// moveSession goes on with a conversation in another folder.
func (w *Window) moveSession(c *Conversation) {
	if c.computer != nil {
		c.hint("Where to? /cd <path>", 3000)
		return
	}
	w.pickFolder("Move This Session to…", c.S.Cwd, func(path string) {
		switch {
		case path == c.S.Cwd || c.closed:
		case c.Working():
			d := adw.NewAlertDialog("Move This Session?", "The session is still working. Moving stops it, and the conversation goes on in the new folder.")
			d.AddResponse("cancel", "Cancel")
			d.AddResponse("move", "Move")
			d.SetResponseAppearance("move", adw.ResponseDestructive)
			d.ConnectResponse(func(r string) {
				if r == "move" && !c.closed {
					c.moveTo(path)
				}
			})
			d.Present(w)
		default:
			c.moveTo(path)
		}
	})
}

func (w *Window) say(title, text string) {
	d := adw.NewAlertDialog(title, text)
	d.AddResponse("ok", "OK")
	d.Present(w)
}

func (w *Window) confirm(title, text string, f func(yes bool)) { w.ask(title, text, "Close", f) }

func (w *Window) ask(title, text, action string, f func(yes bool)) {
	d := adw.NewAlertDialog(title, text)
	d.AddResponse("cancel", "Cancel")
	d.AddResponse("close", action)
	d.SetResponseAppearance("close", adw.ResponseDestructive)
	d.SetDefaultResponse("close")
	d.SetCloseResponse("cancel")
	d.ConnectResponse(func(r string) { f(r == "close") })
	d.Present(w)
}

// --- closing ---------------------------------------------------------------------------

func (w *Window) drop(t tab) {
	delete(w.app.byTab, glib.InternObject(t).Native())
	t.leave()
	w.app.publish()
	if c, ok := t.(*Conversation); ok {
		w.app.WithdrawNotification(c.S.ID)
		w.app.waits = append(w.app.waits, c.Close())
	}
	if f, ok := t.(*fileView); ok {
		f.closed = true
		f.endClicks()
		after(1000, func() bool { // once its tab is gone
			f.save() // done already, unless it failed
			f.emptied = true
			takeApart(f)
			takeApart(f.view)
			return false
		})
	}
}

func (w *Window) closeRequest() bool {
	if w.closing {
		return false
	}
	if !w.force && w.running() != "" {
		w.closeWarning()
		return true
	}
	if len(w.app.windows) == 1 { // the last one: its tabs come back at the next start
		w.app.saveNow()
		w.app.frozen = true
	} else if w.project != nil {
		w.app.park(w.state())
	}
	w.end()
	w.app.Save()
	return false
}

// running says what would stop with closing this window; "" if nothing: only the last one can end
// the server.
func (w *Window) running() string {
	if len(w.app.windows) > 1 {
		return ""
	}
	return w.app.running()
}

// closeWarning asks before closing a window where something runs, as the restart does: close
// now, or once it is done. What runs is shown as it changes.
func (w *Window) closeWarning() {
	note := "Closing stops that, as the server ends with the app. The tabs come back the next time you start it."
	d := adw.NewAlertDialog("Close This Window?", "")
	open := true
	show := func() bool {
		if open {
			text := w.running()
			if text == "" {
				text = "Nothing runs now."
			}
			d.SetBody(text + "\n\n" + note)
		}
		return open
	}
	show()
	after(500, show)
	d.AddResponse("cancel", "Cancel")
	if w.closeWaits {
		d.SetResponseLabel("cancel", "Don't Close")
	}
	d.AddResponse("now", "Close Now")
	d.SetResponseAppearance("now", adw.ResponseDestructive)
	d.AddResponse("wait", "Close When Done")
	d.SetResponseAppearance("wait", adw.ResponseSuggested)
	d.SetDefaultResponse("wait")
	d.SetCloseResponse("close")
	d.ConnectResponse(func(r string) {
		open = false
		switch r {
		case "now":
			w.force = true
			w.Close()
		case "wait":
			w.waitToClose()
		case "cancel":
			w.closeWaits = false
		}
	})
	d.Present(w)
}

// waitToClose closes the window once nothing runs in it.
func (w *Window) waitToClose() {
	if w.closeWaits {
		return
	}
	w.closeWaits = true
	after(1000, func() bool {
		switch {
		case !w.closeWaits || w.closing:
			return false
		case w.running() == "":
			w.force = true
			w.Close()
			return false
		}
		return true
	})
}

// end stops the claudes of this window and forgets it.
func (w *Window) end() {
	w.closing = true
	delete(copiedNotes, glib.InternObject(w).Native())
	for _, t := range w.tabs() {
		if c, ok := t.(*Conversation); ok {
			c.goesOn = true
		}
		w.drop(t)
	}
	w.app.windows = slices.DeleteFunc(w.app.windows, func(o *Window) bool { return o == w })
	if len(w.app.windows) == 0 {
		idle(w.app.Application.Quit) // also with a picture open
	}
}

// --- state -----------------------------------------------------------------------------

func (w *Window) state() windowState {
	if w.project != nil {
		for _, c := range w.conversations() {
			if c.computer == nil {
				w.project.Remember(c.S.ID)
			}
		}
	}
	st := windowState{ID: w.id, Project: w.project, Maximized: w.IsMaximized(), Layout: w.layout.state(w.active),
		Tools: w.tools.state()}
	if v := w.agent; v != nil {
		st.Tools.Agent = &agentRef{Session: v.c.S.ID, ID: v.a.ID, ToolUse: v.a.ToolUseID, Kind: v.a.Kind, Text: v.a.Text}
	}
	st.Groups = project.UsedGroups(st.Layout.all(), func(id string) (project.Group, bool) {
		if g := w.app.group(id); g != nil {
			return g.Group, true
		}
		return project.Group{}, false
	})
	st.Width, st.Height = w.DefaultSize()
	return st
}

func (w *Window) restore(st windowState) {
	w.project = st.Project
	if st.ID != "" {
		w.id = st.ID
	}
	w.showProject()
	if st.Width > 0 && st.Height > 0 {
		w.SetDefaultSize(st.Width, st.Height)
	}
	if st.Maximized {
		w.Maximize()
	}
	tools := st.Tools
	if tools == nil {
		tools = toolsFrom(st)
	}
	w.tools.restore(tools)
	w.app.knowGroups(st.Groups)
	if w.layout = w.build(st.Layout); w.layout != nil {
		w.put(w.layout, w.layout.widget())
		w.stack.SetVisibleChildName("tabs")
		w.mark()
	}
	if r := tools.Agent; r != nil { // the agent it showed, if its session is still open
		for _, c := range w.conversations() {
			if c.S.ID == r.Session {
				w.showAgent(c, claude.Agent{ID: r.ID, ToolUseID: r.ToolUse, Kind: r.Kind, Text: r.Text})
				if !slices.Contains(tools.Shown, "agent") {
					w.tools.hide("agent")
				}
				break
			}
		}
	}
	for _, id := range tools.Shown { // after the agent, which would hide another in its place
		if id != "agent" {
			w.tools.show(id)
		}
	}
	if w.todoWanted { // it was a tab
		w.showTodo(false)
	}
	w.showTitle()
	w.Present()
}

// hasFocus is whether the focus is in a widget.
func hasFocus(w gtk.Widgetter) bool {
	return gtk.BaseWidget(w).StateFlags()&gtk.StateFlagFocusWithin != 0
}
