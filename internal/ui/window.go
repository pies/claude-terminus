package ui

import (
	"fmt"
	"slices"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	glibv2 "github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"claude-terminus/internal/claude"
)

// Window has tabs with conversations.
type Window struct {
	*adw.ApplicationWindow
	app      *App
	view     *adw.TabView
	title    *adw.WindowTitle
	stack    *gtk.Stack // the tabs, or a page that says there are none
	menuPage *adw.TabPage
	closing  bool
	force    bool
}

func (a *App) newWindow() *Window {
	w := &Window{ApplicationWindow: adw.NewApplicationWindow(&a.Application.Application), app: a,
		view: adw.NewTabView(), title: adw.NewWindowTitle("Claude Terminus", ""), stack: gtk.NewStack()}
	a.windows = append(a.windows, w)
	w.SetTitle("Claude Terminus")
	w.SetDefaultSize(1200, 850)
	w.view.SetShortcuts(adw.TabViewShortcutNone) // ours are in appKeys
	menu := gio.NewMenu()
	menu.Append("Rename…", "win.rename-tab")
	menu.Append("Copy Session ID", "win.copy-id")
	menu.Append("Close", "win.close-menu-tab")
	w.view.SetMenuModel(menu)

	bar := adw.NewTabBar()
	bar.SetView(w.view)
	bar.SetAutohide(false)
	bar.SetExpandTabs(true)
	plusMenu := gio.NewMenu()
	plusMenu.Append("New Session Here", "win.new-here")
	plusMenu.Append("Open a Session…", "win.launch")
	plus := adw.NewSplitButton()
	plus.SetIconName("list-add-symbolic")
	plus.AddCSSClass("flat")
	plus.SetTooltipText("New tab: new or earlier session (Ctrl+Shift+O)")
	plus.SetMenuModel(plusMenu)
	plus.ConnectClicked(w.launch)
	bar.SetEndActionWidget(plus)

	header := adw.NewHeaderBar()
	header.SetTitleWidget(w.title)
	empty := adw.NewStatusPage()
	empty.SetTitle("No Session Open")
	open := gtk.NewButtonWithLabel("Open a Session…")
	open.SetHAlign(gtk.AlignCenter)
	open.SetCSSClasses([]string{"pill", "suggested-action"})
	open.ConnectClicked(w.launch)
	empty.SetChild(open)
	w.stack.AddNamed(empty, "empty")
	w.stack.AddNamed(w.view, "tabs")
	content := adw.NewToolbarView()
	content.AddTopBar(header)
	content.AddTopBar(bar)
	content.SetContent(w.stack)
	w.SetContent(content)
	w.actions()

	w.view.ConnectClosePage(func(page *adw.TabPage) bool { w.closePage(page); return true })
	w.view.ConnectSetupMenu(func(page *adw.TabPage) {
		if page != nil { // (nil when the menu closes, before its action runs)
			w.menuPage = page
		}
	})
	w.view.ConnectCreateWindow(func() *adw.TabView { // a tab dragged out
		n := a.newWindow()
		n.Present()
		return n.view
	})
	w.view.ConnectPageAttached(func(page *adw.TabPage, _ int) {
		w.stack.SetVisibleChildName("tabs")
		if c := a.conversation(page); c != nil {
			w.adopt(c)
		}
		a.Save()
	})
	w.view.ConnectPageDetached(func(*adw.TabPage, int) {
		a.Save()
		glib.IdleAdd(func() {
			if w.view.NPages() == 0 && !w.closing {
				w.Close()
			}
		})
	})
	w.view.ConnectPageReordered(func(*adw.TabPage, int) { a.Save() })
	w.view.NotifyProperty("selected-page", func() { glib.IdleAdd(w.selected) })
	w.NotifyProperty("is-active", func() {
		if w.IsActive() {
			w.seen()
		}
	})
	w.ConnectCloseRequest(w.closeRequest)
	return w
}

func (a *App) conversation(page *adw.TabPage) *Conversation {
	if page == nil {
		return nil
	}
	return a.byTab[glib.InternObject(page.Child()).Native()]
}

func (w *Window) current() *Conversation { return w.app.conversation(w.view.SelectedPage()) }

func (w *Window) conversations() []*Conversation {
	var out []*Conversation
	for i := range w.view.NPages() {
		if c := w.app.conversation(w.view.NthPage(i)); c != nil {
			out = append(out, c)
		}
	}
	return out
}

func (w *Window) actions() {
	add := func(name string, f func()) {
		act := gio.NewSimpleAction(name, nil)
		act.ConnectActivate(func(*glibv2.Variant) { f() })
		w.AddAction(act)
	}
	add("new-here", w.newHere)
	add("launch", w.launch)
	add("close-tab", func() {
		if p := w.view.SelectedPage(); p != nil {
			w.view.ClosePage(p)
		}
	})
	add("next-tab", func() { w.step(1) })
	add("prev-tab", func() { w.step(-1) })
	move := func(by int) func() {
		return func() {
			if p := w.view.SelectedPage(); p != nil {
				if to := w.view.PagePosition(p) + by; to >= 0 && to < w.view.NPages() {
					w.view.ReorderPage(p, to)
				}
			}
		}
	}
	add("tab-left", move(-1))
	add("tab-right", move(1))
	for n := 1; n <= 9; n++ {
		add(fmt.Sprintf("tab-%d", n), func() {
			if n <= w.view.NPages() {
				w.view.SetSelectedPage(w.view.NthPage(n - 1))
			}
		})
	}
	add("rename-tab", func() {
		if c := w.app.conversation(w.menuPage); c != nil {
			w.rename(c)
		}
	})
	add("copy-id", func() {
		if c := w.app.conversation(w.menuPage); c != nil {
			w.Clipboard().SetText(c.S.ID)
		}
	})
	add("close-menu-tab", func() {
		if w.app.conversation(w.menuPage) != nil {
			w.view.ClosePage(w.menuPage)
		}
	})
}

// step goes to the next or previous tab, around the ends.
func (w *Window) step(by int) {
	if n := w.view.NPages(); n > 1 {
		i := (w.view.PagePosition(w.view.SelectedPage()) + by + n) % n
		w.view.SetSelectedPage(w.view.NthPage(i))
	}
}

// --- tabs ------------------------------------------------------------------------------

// add opens a conversation in a tab.
func (w *Window) add(c *Conversation, after bool) *adw.TabPage {
	w.app.byTab[glib.InternObject(c.Box).Native()] = c
	at := w.view.NPages()
	if p := w.view.SelectedPage(); after && p != nil {
		at = w.view.PagePosition(p) + 1
	}
	page := w.view.Insert(c, at)
	w.adopt(c)
	return page
}

// adopt makes this the window a conversation reports to.
func (w *Window) adopt(c *Conversation) {
	c.OnChange = func() { w.update(c) }
	c.OnAttention = func(what string) { w.app.attention(w, c, what) }
	w.update(c)
}

// OpenNew starts a session in a folder.
func (w *Window) OpenNew(cwd, account, model string) {
	c := NewConversation(newID(), cwd, account, model, false)
	w.view.SetSelectedPage(w.add(c, true))
}

// OpenSession goes to a session's tab, or opens it in one.
func (w *Window) OpenSession(i *claude.SessionInfo, account, model string) {
	if slices.Contains(w.app.openIDs(), i.ID) {
		w.app.focusSession(i.ID)
		return
	}
	cwd := i.Cwd
	if !claude.IsDir(cwd) {
		w.say("The folder is gone", fmt.Sprintf("This session was in %s.", claude.ShortPath(cwd)))
		return
	}
	c := NewConversation(i.ID, cwd, account, model, true)
	c.S.Title = i.DisplayTitle()
	w.view.SetSelectedPage(w.add(c, true))
}

// newHere starts a session at once, in the folder and with the account of the current tab.
func (w *Window) newHere() {
	cwd, account := claude.Home, w.app.account
	if c := w.current(); c != nil {
		account = c.Account
		if claude.IsDir(c.S.Cwd) {
			cwd = c.S.Cwd
		}
	}
	w.OpenNew(cwd, account, "")
}

// selected is called when another tab shows.
func (w *Window) selected() {
	c := w.current()
	if c == nil || w.closing {
		return
	}
	c.Open()
	c.Focus()
	w.seen()
	w.update(c)
}

// seen takes the marks off the current tab.
func (w *Window) seen() {
	if c := w.current(); c != nil && w.IsActive() {
		w.view.SelectedPage().SetNeedsAttention(false)
		w.app.WithdrawNotification(c.S.ID)
	}
}

func (w *Window) update(c *Conversation) {
	page := w.view.Page(c)
	if page == nil {
		return
	}
	s := c.S
	page.SetTitle(c.Label())
	page.SetTooltip(claude.ShortPath(s.Cwd))
	icon := ""
	switch {
	case s.State() == "waiting":
		icon = "dialog-question-symbolic"
	case s.State() == "error":
		icon = "dialog-error-symbolic"
	case len(s.Agents) > 0:
		icon = "system-users-symbolic"
	case slices.ContainsFunc(s.Background, func(t claude.Task) bool { return t.Kind == "monitor" }):
		icon = "view-reveal-symbolic"
	case len(s.Background) > 0:
		icon = "utilities-terminal-symbolic"
	}
	if icon == "" {
		page.SetIcon(nil)
	} else {
		page.SetIcon(gio.NewThemedIcon(icon))
	}
	page.SetLoading(s.State() == "working")
	if w.current() == c {
		w.title.SetTitle(c.Label())
		w.title.SetSubtitle(claude.ShortPath(s.Cwd))
		w.SetTitle(c.Label())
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

func (w *Window) say(title, text string) {
	d := adw.NewAlertDialog(title, text)
	d.AddResponse("ok", "OK")
	d.Present(w)
}

func (w *Window) confirm(title, text string, f func(yes bool)) {
	d := adw.NewAlertDialog(title, text)
	d.AddResponse("cancel", "Cancel")
	d.AddResponse("close", "Close")
	d.SetResponseAppearance("close", adw.ResponseDestructive)
	d.SetDefaultResponse("close")
	d.SetCloseResponse("cancel")
	d.ConnectResponse(func(r string) { f(r == "close") })
	d.Present(w)
}

// --- closing ---------------------------------------------------------------------------

func (w *Window) closePage(page *adw.TabPage) {
	c := w.app.conversation(page)
	finish := func(yes bool) {
		if yes && c != nil {
			w.drop(c)
		}
		w.view.ClosePageFinish(page, yes)
	}
	if c != nil && c.Working() {
		w.confirm("Close this tab?", "Claude is still working here. You can open the session again later.", finish)
		return
	}
	finish(true)
}

func (w *Window) drop(c *Conversation) {
	delete(w.app.byTab, glib.InternObject(c.Box).Native())
	w.app.WithdrawNotification(c.S.ID)
	w.app.waits = append(w.app.waits, c.Close())
}

func (w *Window) closeRequest() bool {
	if w.closing {
		return false
	}
	busy := 0
	for _, c := range w.conversations() {
		if c.Working() {
			busy++
		}
	}
	if busy > 0 && !w.force {
		text := "Claude is still working in a tab."
		if busy > 1 {
			text = fmt.Sprintf("Claude is still working in %d tabs.", busy)
		}
		if len(w.app.windows) == 1 {
			text += " The tabs come back the next time you start the app."
		}
		w.confirm("Close this window?", text, func(yes bool) {
			if yes {
				w.force = true
				w.Close()
			}
		})
		return true
	}
	if len(w.app.windows) == 1 { // the last one: its tabs come back at the next start
		w.app.saveNow()
		w.app.frozen = true
	}
	w.end()
	w.app.Save()
	return false
}

// end stops the claudes of this window and forgets it.
func (w *Window) end() {
	w.closing = true
	for _, c := range w.conversations() {
		w.drop(c)
	}
	w.app.windows = slices.DeleteFunc(w.app.windows, func(o *Window) bool { return o == w })
}

// --- state -----------------------------------------------------------------------------

func (w *Window) state() windowState {
	st := windowState{Maximized: w.IsMaximized()}
	st.Width, st.Height = w.DefaultSize()
	for i, c := range w.conversations() {
		if c == w.current() {
			st.Selected = i
		}
		st.Tabs = append(st.Tabs, tabState{c.S.ID, c.S.Cwd, c.Account, c.Model(), c.S.Mode, c.S.Title})
	}
	return st
}

func (w *Window) restore(st windowState) {
	if st.Width > 0 && st.Height > 0 {
		w.SetDefaultSize(st.Width, st.Height)
	}
	if st.Maximized {
		w.Maximize()
	}
	for _, t := range st.Tabs {
		c := NewConversation(t.ID, t.Cwd, t.Account, t.Model, claude.FindTranscript(t.ID) != "")
		c.S.Title, c.S.Mode = t.Title, t.Mode
		c.bar.update()
		w.add(c, false)
	}
	if st.Selected < w.view.NPages() {
		w.view.SetSelectedPage(w.view.NthPage(st.Selected))
	}
	w.Present()
}
