package ui

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	glibv2 "github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/graphene"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/markdown"
	"claude-terminus/internal/project"
	"claude-terminus/internal/todo"
)

const (
	navWidth = 240 // the navigation at the left, with its margin
)

// todoView is the To Do sidebar: what Claude needs from the user, then the list as themes with
// tasks to tick.
type todoView struct {
	subs map[string][2]int // the tasks with subtasks: how many are done, of how many
	*gtk.Box
	app   *App
	list  *todo.Compiler
	win   *Window // the window whose sidebar it is in; nil once it is not
	entry *gtk.Entry

	status, errorText *gtk.Label
	spinner           *adw.Spinner
	search            *gtk.SearchEntry
	add               *gtk.MenuButton   // it opens the field to add a task
	pending, all      *gtk.ToggleButton // which items show: the open ones, or the done too
	body, nav         *gtk.Box
	scroll            *gtk.ScrolledWindow
	themes            []gtk.Widgetter // what the navigation's buttons go to
	here              []*gtk.Button
	navNames          []string // the side list's names and counts, for the button that shows them when it is hidden
	navCounts         []int
	navGo             []func() // what a click on each does: go to its theme
	themesBtn         *gtk.Button
	bar               *gtk.Box // its buttons: in the tool window's header
	more              *gtk.MenuButton
	searchBox         *gtk.Box // the search field, or narrow, its button
	searchBtn         *gtk.MenuButton
	feed              *feedView                         // under the list: what is new in the sources
	current           string                            // the ID of the task whose session the window's tab shows
	currentRow        gtk.Widgetter                     // its row (or frame) in the list
	asks              map[string][]func() gtk.Widgetter // by task ID: what Claude asks or checks about it
	placed            map[string]bool                   // the tasks whose asks are in their frame
	toComposer        bool                              // the composer was just opened: scroll to it
	sortHere          gtk.Widgetter                     // the sort button: Open | All come after it in the bar
	went              int                               // the theme last clicked in the side list; -1: none
	wentAt            float64                           // where the page went for it: while it stays there, that theme is marked

	drafts      map[string]string // texts being typed, by question or task
	composing   string            // the task (with its theme) a session is being started for
	composer    *gtk.Entry
	openClosed  bool
	shown       string // what is on the screen, to draw it again only when that changed
	dating      bool   // the items' times are read from the history
	headClicked string // the theme whose heading was clicked last, and when: two clicks soon are a double click
	headAt      time.Time
}

// --- the lists -------------------------------------------------------------------------

// todoOf is a project's list, or the app's; nil if there is none.
func (a *App) todoOf(p *project.Project) *todo.Compiler {
	if a.todoConfig == nil {
		a.todoConfig = todo.LoadConfig()
	}
	cfg := a.todoConfig
	if p != nil && p.Todo != "" {
		if own := cfg.ForProject(p.Name, p.Folder, p.Todo); own.Target != cfg.Target {
			cfg = own
		}
	}
	if cfg.Target == "" {
		return nil
	}
	if t := a.todos[cfg.Target]; t != nil && (cfg.Project == "") == (t.Project == "") {
		if cfg.Project != "" && (t.Project != cfg.Project || t.Folder != cfg.Folder) && !t.Busy() {
			t.Project, t.Folder = cfg.Project, cfg.Folder
		}
		return t
	}
	t := a.newTodo(cfg)
	a.todos[cfg.Target] = t
	return t
}

func (w *Window) todoList() *todo.Compiler { return w.app.todoOf(w.project) }

// todoChanged is called after another file was chosen: open tabs show the new list.
func (a *App) todoChanged() {
	a.todoConfig = nil
	for _, w := range a.windows {
		w.showProject()
		w.refreshTodo()
	}
	a.Save()
}

// todoFileRow chooses the file of a list. what says what is used without one.
func (w *Window) todoFileRow(title, what string, files func() (source, target string), set func(path string)) *adw.ActionRow {
	row := adw.NewActionRow()
	row.SetTitle(title)
	row.SetUseMarkup(false)
	row.SetSubtitleLines(2)
	var none *gtk.Button
	show := func() {
		source, target := files()
		none.SetVisible(target != "")
		if target == "" {
			row.SetSubtitle(what)
			return
		}
		row.SetSubtitle(claude.ShortPath(source)) // Claude's list is in the app's own database
	}
	none = iconButton("edit-clear-symbolic", "No file", func() { set(""); show() })
	choose := iconButton("document-open-symbolic", "Choose a file", func() {
		d := gtk.NewFileDialog()
		d.SetTitle(title)
		from := w.projectFolder()
		if _, target := files(); target != "" {
			from = filepath.Dir(target)
		}
		d.SetInitialFolder(gio.NewFileForPath(cmp.Or(from, claude.Home)))
		d.Open(context.Background(), &w.ApplicationWindow.Window, func(res gio.AsyncResulter) {
			if f, err := d.OpenFinish(res); err == nil && f != nil && f.Path() != "" {
				set(f.Path())
				show()
			}
		})
	})
	row.AddSuffix(none)
	row.AddSuffix(choose)
	row.SetActivatableWidget(choose)
	show()
	return row
}

func (a *App) newTodo(cfg *todo.Config) *todo.Compiler {
	t := todo.NewCompiler(cfg)
	t.Post = func(f func()) { idle(f) }
	t.After = func(d time.Duration, f func()) {
		after(uint(d.Milliseconds()), func() bool { f(); return false })
	}
	t.Changed = func() {
		for _, v := range a.todoViews() {
			if v.list == t {
				v.render()
			}
		}
	}
	t.OnEvent = func(e todo.Event) { a.eventHappened(t, e) }
	t.Scope = func() todo.Scope {
		s := todo.Scope{Yes: map[string]bool{}, No: map[string]bool{}, Open: map[string]bool{}}
		add := func(p *project.Project, ids []string) {
			for _, id := range append(ids, p.Sessions...) {
				if a.todoOf(p) == t && (cfg.Project != "" || cfg.IsWork(p.Folder)) {
					s.Yes[id] = true
				} else {
					s.No[id] = true
				}
			}
		}
		for _, w := range a.windows {
			var ids []string
			for _, c := range w.conversations() {
				ids = append(ids, c.S.ID)
				s.Open[c.S.ID] = true
			}
			if w.project != nil {
				add(w.project, ids)
			}
		}
		for _, st := range a.closed {
			add(st.Project, nil)
		}
		for _, k := range t.State.Checks {
			s.Yes[k.Session] = true
			if !k.Over() {
				s.Open[k.Session] = true
			}
		}
		for id := range s.Yes {
			delete(s.No, id)
		}
		return s
	}
	t.Account = func() string {
		if w := a.workWindow(t); w != nil {
			return w.project.Account
		}
		for _, v := range a.todoViews() {
			if v.win != nil && v.list == t {
				return v.win.Account()
			}
		}
		return ""
	}
	if cfg.PausedBy != "" {
		t.Other = func() bool { return a.onBus(cfg.PausedBy) && cfg.ShownThere() }
	}
	return t
}

// onBus says whether an app runs.
func (a *App) onBus(name string) bool {
	bus := a.DBusConnection()
	if bus == nil {
		return false
	}
	v, err := bus.CallSync(context.Background(), "org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus", "NameHasOwner",
		glibv2.NewVariantTuple([]*glibv2.Variant{glibv2.NewVariantString(name)}), nil, gio.DBusCallFlagsNone, 1000)
	return err == nil && v.ChildValue(0).Boolean()
}

// workWindow is the open project of a list, or nil.
func (a *App) workWindow(t *todo.Compiler) *Window {
	for _, w := range a.windows {
		if w.project != nil && !w.closing && a.todoOf(w.project) == t && (t.Project != "" || t.IsWork(w.project.Folder)) {
			return w
		}
	}
	return nil
}

func (a *App) todoViews() (out []*todoView) {
	for _, w := range a.windows {
		if w.todo != nil {
			out = append(out, w.todo)
		}
	}
	return out
}

// noTodoFile says that To Do needs a file first.
func (w *Window) noTodoFile() {
	t := adw.NewToast("To Do has no to-do file yet: choose one in Preferences")
	t.SetButtonLabel("Preferences")
	t.ConnectButtonClicked(w.app.showPreferences)
	w.toasts.AddToast(t)
}

// --- the view ---------------------------------------------------------------------------

func (w *Window) newTodoView() *todoView {
	a, list := w.app, w.todoList()
	if list == nil {
		return nil
	}
	v := &todoView{Box: vbox(0, "todo-view"), app: a, list: list, entry: gtk.NewEntry(), search: gtk.NewSearchEntry(),
		status: label("", "todo-quiet"), errorText: wrapped("", "error"), spinner: adw.NewSpinner(), pending: gtk.NewToggleButtonWithLabel("Open"), all: gtk.NewToggleButtonWithLabel("All"),
		body: vbox(0), nav: vbox(0, "todo-nav"), scroll: gtk.NewScrolledWindow(), drafts: map[string]string{}}
	v.status.SetEllipsize(pango.EllipsizeEnd)
	v.errorText.SetVisible(false)

	// Adding a task is a button with its field in a popover below it.
	v.entry.SetPlaceholderText("Add a task")
	v.entry.AddCSSClass("todo-add")
	v.entry.SetWidthChars(34)
	v.entry.SetTooltipText("Enter adds it; Claude then puts it where it belongs")
	addPop := gtk.NewPopover()
	addPop.SetChild(v.entry)
	v.entry.ConnectActivate(func() {
		text := strings.TrimSpace(v.entry.Text())
		v.entry.SetText("")
		if text != "" {
			list.Add(text)
		}
		addPop.Popdown()
	})
	v.add = gtk.NewMenuButton()
	v.add.SetIconName("ct-add-symbolic")
	v.add.SetTooltipText("Add a task")
	v.add.SetPopover(addPop)
	// The search is a field in the bar, in the room that is left.
	v.search.SetPlaceholderText("Search")
	v.search.SetTooltipText("Search (Ctrl+F); Esc ends it")
	v.search.SetObjectProperty("width-chars", 6)
	v.search.SetHExpand(true)
	v.search.SetVAlign(gtk.AlignCenter)
	v.search.ConnectSearchChanged(func() { v.scroll.VAdjustment().SetValue(0); v.render() })
	v.search.ConnectStopSearch(func() { v.search.SetText(""); v.searchBtn.Popdown(); v.Focus() })
	// Narrow, the search is a button, and the field is in its popover; with room, a field.
	v.searchBox = hbox(0)
	v.searchBox.SetHExpand(true)
	v.searchBox.Append(v.search)
	v.searchBtn = gtk.NewMenuButton()
	v.searchBtn.SetIconName("system-search-symbolic")
	v.searchBtn.SetTooltipText("Search (Ctrl+F)")
	v.searchBtn.AddCSSClass("flat")
	v.searchBtn.SetVAlign(gtk.AlignCenter)
	v.searchBtn.SetVisible(false)
	searchPop, popBox := gtk.NewPopover(), hbox(0, "todo-search-pop")
	popBox.SetSizeRequest(260, -1)
	searchPop.SetChild(popBox)
	searchPop.ConnectShow(func() { idle(func() { v.search.GrabFocus() }) })
	v.searchBtn.SetPopover(searchPop)
	v.searchBox.Append(v.searchBtn)
	v.search.ConnectSearchChanged(func() { setClass(v.searchBtn, "todo-shown", v.searching()) })
	addPop.SetHAlign(gtk.AlignStart)     // it is near the left edge: it opens to the right
	v.add.AddCSSClass("todo-add-button") // a button like the sort and Open | All
	v.add.SetVAlign(gtk.AlignCenter)

	// Open | All: the open items only, or the done ones too. Not shown: "Show Done Tasks" in
	// the ⋮ menu sets them.
	v.pending.SetTooltipText("Only what is still to do")
	v.all.SetTooltipText("Done items too, and those closed in the last 7 days")
	v.all.SetGroup(v.pending)
	v.pending.SetActive(list.State.HideDone)
	v.all.SetActive(!list.State.HideDone)
	v.pending.NotifyProperty("active", func() {
		if hide := v.pending.Active(); hide != list.State.HideDone {
			list.State.HideDone = hide
			idle(list.SaveView)
		}
	})

	// While the list updates, a spinner at the start of the line that says so.
	v.spinner.SetVisible(false)
	v.spinner.SetVAlign(gtk.AlignCenter)
	v.spinner.SetSizeRequest(12, 12)
	statusRow := hbox(6)
	statusRow.Append(v.spinner)
	statusRow.Append(v.status)
	bar := hbox(8, "todo-bar")
	// The themes button: a click shows the themes' list at the left of the list, or hides it;
	// pointing at it a second, while that list is hidden, shows them in a popover.
	v.themesBtn = gtk.NewButtonFromIconName("view-list-symbolic")
	v.themesBtn.AddCSSClass("flat")
	// No tooltip: it would come before the popover, and cover it.
	v.themesBtn.SetVAlign(gtk.AlignCenter)
	themesPop, themesList := gtk.NewPopover(), vbox(0, "todo-nav")
	themesPop.SetChild(themesList)
	themesPop.SetHAlign(gtk.AlignStart)
	themesPop.SetAutohide(false) // it shows on pointing: it must not take the pointer
	themesPop.SetParent(v.themesBtn)
	v.ConnectDestroy(themesPop.Unparent)
	hovering, inPop := 0, false // hovering: which pointing it is, 0 for none
	closeSoon := func() {
		after(400, func() bool {
			if hovering == 0 && !inPop {
				themesPop.Popdown()
			}
			return false
		})
	}
	hover := gtk.NewEventControllerMotion()
	hover.ConnectEnter(func(float64, float64) {
		hovering++
		n := hovering
		after(1000, func() bool {
			if hovering == n && !list.State.ShowNav {
				themesPop.Popup()
			}
			return false
		})
	})
	hover.ConnectLeave(func() { hovering = 0; closeSoon() })
	v.themesBtn.AddController(hover)
	inside := gtk.NewEventControllerMotion()
	inside.ConnectEnter(func(float64, float64) { inPop = true })
	inside.ConnectLeave(func() { inPop = false; closeSoon() })
	themesPop.AddController(inside)
	themesPop.ConnectShow(func() {
		for c := themesList.FirstChild(); c != nil; c = themesList.FirstChild() {
			themesList.Remove(c)
		}
		for i, name := range v.navNames {
			i := i
			line := hbox(12)
			l := label(name)
			l.SetHExpand(true)
			l.SetXAlign(0)
			l.SetEllipsize(pango.EllipsizeEnd)
			l.SetMaxWidthChars(30)
			line.Append(l)
			line.Append(label(fmt.Sprint(v.navCounts[i]), "numeric", "todo-nav-count"))
			b := gtk.NewButton()
			b.AddCSSClass("flat")
			b.SetChild(line)
			if i < len(v.here) && v.here[i].HasCSSClass("here") {
				b.AddCSSClass("here")
			}
			b.ConnectClicked(func() {
				themesPop.Popdown()
				if i < len(v.navGo) {
					v.navGo[i]() // as a click in the side list
				}
			})
			themesList.Append(b)
		}
	})
	v.sortHere = v.sortButton()
	more := gtk.NewMenuButton() // the list's own options
	v.more = more
	more.SetIconName("view-more-symbolic")
	more.SetTooltipText("Options")
	more.AddCSSClass("flat")
	more.SetVAlign(gtk.AlignCenter)
	more.SetCreatePopupFunc(func(b *gtk.MenuButton) {
		pop, items := gtk.NewPopover(), vbox(0, "split-menu")
		done := gtk.NewCheckButtonWithLabel("Show Done Tasks")
		done.SetTooltipText("Done tasks too, and those closed in the last 7 days")
		done.SetActive(!v.list.State.HideDone)
		done.ConnectToggled(func() {
			if done.Active() {
				v.all.SetActive(true)
			} else {
				v.pending.SetActive(true)
			}
		})
		done.AddCSSClass("todo-menu-check")
		items.Append(done)
		items.Append(separator())
		v.menuItems(func(text string, f func()) *gtk.Button {
			btn := gtk.NewButton()
			l := label(text)
			l.SetXAlign(0)
			btn.SetChild(l)
			btn.AddCSSClass("flat")
			btn.ConnectClicked(func() { pop.Popdown(); f() })
			items.Append(btn)
			return btn
		})
		pop.SetChild(items)
		b.SetPopover(pop)
	})
	for _, w := range []gtk.Widgetter{v.themesBtn, v.add, v.sortHere, v.searchBox, more} {
		bar.Append(w)
	}
	page := vbox(8, "todo-list")
	page.SetMarginTop(16)
	page.SetMarginBottom(48)
	page.SetMarginStart(20)
	page.SetMarginEnd(20)
	page.Append(statusRow)
	page.Append(v.errorText)
	page.Append(v.body)
	clamp := adw.NewClamp()
	clamp.SetMaximumSize(720)
	clamp.SetTighteningThreshold(720)
	clamp.SetChild(page)
	v.scroll.SetChild(clamp)
	v.scroll.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	v.scroll.SetVExpand(true)
	// The themes, at the left when there is room for them: click one to go there.
	nav := gtk.NewScrolledWindow()
	nav.SetChild(v.nav)
	nav.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	nav.SetPropagateNaturalHeight(true)
	nav.SetSizeRequest(navWidth-16, -1)
	nav.SetHAlign(gtk.AlignStart)
	nav.SetVAlign(gtk.AlignStart)
	nav.SetMarginTop(20)
	nav.SetMarginBottom(20)
	nav.SetMarginStart(8)
	nav.SetVisible(false)
	over := gtk.NewOverlay()
	over.SetChild(v.scroll)
	over.AddOverlay(nav)
	over.SetVExpand(true)
	over.AddCSSClass("todo-body")
	column := vbox(0)
	top := vbox(0) // the list's bars: hidden with it
	v.bar = bar    // in the To Do tool window's header
	bar.SetHExpand(true)
	column.Append(top)
	// What is new in the sources: the New tool window shows it.
	v.feed = v.newFeed()
	column.Append(over)
	bin := adw.NewBreakpointBin()
	bin.SetSizeRequest(200, 120)
	bin.SetVExpand(true)
	bin.SetChild(column)
	// The navigation, when the user wants it.
	showNav := func() {
		on := list.State.ShowNav
		nav.SetVisible(on)
		setClass(v.themesBtn, "todo-shown", on)
		clamp.SetMarginStart(0)
		if on {
			clamp.SetMarginStart(navWidth)
		}
	}
	showNav()
	v.themesBtn.ConnectClicked(func() {
		hovering = 0
		themesPop.Popdown()
		list.State.ShowNav = !list.State.ShowNav
		showNav()
		idle(list.SaveView)
	})
	narrow := adw.NewBreakpoint(adw.BreakpointConditionParse(fmt.Sprintf("max-width: %dpx", searchField)))
	narrow.ConnectApply(func() {
		v.searchBox.Remove(v.search)
		popBox.Append(v.search)
		v.searchBtn.SetVisible(true)
		v.searchBox.SetHExpand(false)
	})
	narrow.ConnectUnapply(func() {
		v.searchBtn.Popdown()
		popBox.Remove(v.search)
		v.searchBox.Prepend(v.search)
		v.searchBtn.SetVisible(false)
		v.searchBox.SetHExpand(true)
	})
	bin.AddBreakpoint(narrow)
	v.Append(bin)
	adj := v.scroll.VAdjustment()
	adj.ConnectValueChanged(v.showPlace)
	adj.ConnectChanged(func() { idle(v.showPlace) }) // where they are is known after the layout

	open, seen := true, -1
	ticks := 0
	v.ConnectDestroy(func() { open = false })
	after(1000, func() bool {
		if !open || v.win == nil && ticks > 5 {
			return false // it is no longer in a window
		}
		if now := list.Version(); now != seen {
			seen = now
			v.render()
		}
		v.feed.update()
		if ticks++; ticks%30 == 3 {
			list.Look()
			v.showStatus()
			if q, ok := list.NextResolve(time.Now()); ok {
				v.startCheck(q) // a task that may be done: a session checks it
			}
			for _, e := range list.DueEvents(time.Now()) { // a time came
				v.app.eventHappened(list, e)
			}
			if q, ok := list.NextEventCheck(time.Now()); ok {
				v.startCheck(q) // has what a task waits for happened?
			}
		}
		return true
	})
	v.render()
	return v
}

func (v *todoView) Focus() { v.add.GrabFocus() }

// searchField: up to this width the search is a button (its field in a popover), not a field.
const searchField = 460

func (v *todoView) startSearch() {
	if v.searchBtn.Visible() {
		v.searchBtn.Popup()
		return
	}
	v.search.GrabFocus()
}
func (v *todoView) searching() bool { return strings.TrimSpace(v.search.Text()) != "" }
func (v *todoView) terms() []string { return strings.Fields(strings.ToLower(v.search.Text())) }

// headParts are what of the header the user may hide.
func (v *todoView) headParts() []toolPart {
	return []toolPart{{"themes", "Themes", v.themesBtn}, {"add", "Add", v.add}, {"sort", "Sort", v.sortHere},
		{"search", "Search", v.searchBox}, {"options", "Options", v.more}}
}

// menuItems are the list's own options, in its ⋮ menu.
func (v *todoView) menuItems(item func(text string, f func()) *gtk.Button) {
	list := v.list
	refresh := item("Update Now", list.Refresh)
	refresh.SetTooltipText("Read Jira, the notes and the sessions again")
	refresh.SetSensitive(!list.Paused() && !list.Busy())
	item("Open My Notes", func() { openPath(list.Source, 0, v) })
	item("Undo Last Update", list.Undo).SetSensitive(list.CanUndo())
}

func (v *todoView) later(f func())   { idle(f) } // the row of the button goes away
func (v *todoView) redraw()          { v.later(v.render) }
func (v *todoView) openURL(u string) { openLink(u, v) }

func (v *todoView) Label() string {
	n := 0
	if !v.list.Paused() {
		n = len(v.list.State.Questions)
	}
	for _, k := range v.list.State.Checks {
		if k.State == "waiting" {
			n++
		}
	}
	if n > 0 {
		return fmt.Sprintf("To Do (%d)", n) // what waits for the user
	}
	return "To Do"
}

// --- showing it ------------------------------------------------------------------------

func (v *todoView) showStatus() {
	t := v.list
	var parts []string
	if n := todo.OpenCount(todo.Parse(t.Text())); n > 0 {
		parts = append(parts, fmt.Sprintf("%d open", n))
	}
	switch at := (todo.Entry{At: t.State.Compiled}).Time(); {
	case t.Paused():
		parts = append(parts, "Claude Terminal keeps the list: close its To Do tab to go on here")
	case t.Busy():
		parts = append(parts, "updating…")
	case t.State.Compiled > 0:
		parts = append(parts, "updated "+claude.Ago(at))
	default:
		parts = append(parts, "not updated yet")
	}
	mcp, tip := v.mcpStatus()
	if mcp != "" {
		parts = append(parts, mcp)
	}
	v.status.SetText(strings.Join(parts, " · "))
	v.status.SetTooltipText(tip)
	v.spinner.SetVisible(t.Busy())
	v.errorText.SetVisible(t.Error != "")
	v.errorText.SetText("Could not update the list: " + t.Error)
}

// mcpStatus is what the Terminus MCP of sessions does with the list: the sessions that have it
// now, and its calls today, in short; all of it for the tooltip.
func (v *todoView) mcpStatus() (short, long string) {
	y, m, d := time.Now().Date()
	act := v.list.MCPActivity(time.Date(y, m, d, 0, 0, 0, 0, time.Local))
	if len(act.Sessions) == 0 && len(act.Calls) == 0 {
		return "", ""
	}
	name := func(session string) string {
		if c := v.app.session(session); c != nil && c.S.Title != "" {
			return c.S.Title
		}
		if len(session) > 8 {
			return session[:8]
		}
		return session
	}
	verb := map[string]string{"todo_list": "read the list", "todo_add": "added", "todo_update": "changed", "todo_done": "ticked", "todo_wait": "set what waits"}
	plural := func(n int, one string) string {
		if n == 1 {
			return "1 " + one
		}
		return fmt.Sprintf("%d %ss", n, one)
	}
	var said []string
	if n := len(act.Sessions); n > 0 {
		said = append(said, plural(n, "session"))
	}
	var b strings.Builder
	if len(act.Sessions) > 0 {
		b.WriteString("Sessions with the Terminus MCP now:\n")
		for _, s := range act.Sessions {
			b.WriteString("  " + name(s) + "\n")
		}
	}
	if n := len(act.Calls); n > 0 {
		last := act.Calls[0]
		what := verb[last.Tool]
		if last.What != "" {
			what += " “" + last.What + "”"
		}
		said = append(said, fmt.Sprintf("%s today, last %s %s", plural(n, "call"), what, claude.Ago(last.At)))
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString("Calls today:\n")
		for i, c := range act.Calls {
			if i == 15 {
				fmt.Fprintf(&b, "  … and %d more\n", n-i)
				break
			}
			line := c.At.Format("15:04") + "  " + verb[c.Tool]
			if c.What != "" {
				line += " “" + c.What + "”"
			}
			b.WriteString("  " + line + "  (" + name(c.Session) + ")\n")
		}
	}
	return "MCP: " + strings.Join(said, ", "), strings.TrimRight(b.String(), "\n")
}

func (v *todoView) render() {
	t := v.list
	text := t.Text()
	v.showStatus()
	if v.win != nil { // the header's button says what waits for the user
		v.win.todoBtn.SetTooltipText(v.win.app.withKey(v.Label(), "win.todo"))
	}
	v.pending.SetActive(t.State.HideDone)
	v.all.SetActive(!t.State.HideDone)
	items, terms := todo.Parse(text), v.terms()
	all := len(items)
	var closed []todo.Entry
	if !t.State.HideDone {
		for _, e := range t.Closed() {
			if matches(e.Theme+" "+e.Text, terms) {
				closed = append(closed, e)
			}
		}
	}
	questions, checks := t.State.Questions, t.State.Checks
	if t.Paused() || len(terms) > 0 {
		questions = nil
	}
	if len(terms) > 0 {
		checks = nil
	}
	// The app's own checks of whether a task is done show under the task once they are over.
	checks = slices.DeleteFunc(slices.Clone(checks), func(k todo.Check) bool { return (k.IsResolve() || k.IsEvent()) && k.State == "done" })
	v.subs = map[string][2]int{} // before the filters: all the subtasks count
	var count func([]*todo.Item)
	count = func(items []*todo.Item) {
		for _, it := range items {
			if it.Depth > 0 && len(it.Children) > 0 {
				n := 0
				for _, c := range it.Children {
					if c.Done {
						n++
					}
				}
				v.subs[it.ID] = [2]int{n, len(it.Children)}
			}
			count(it.Children)
		}
	}
	count(items)
	if len(terms) > 0 {
		items = v.filter(items, "", terms, t.Origins())
	}
	v.stamp(text)
	if t.State.HideDone {
		items = openOnly(items)
	}
	items = v.sorted(withOthers(items))
	shown := fmt.Sprintf("%q %v %v %v %v %v %v %v %v %q %q %v", text, checks, t.State.HideDone, questions, t.State.Changes, closed,
		v.openClosed, t.State.MRs, terms, v.composing, t.State.Collapsed, t.State.NotDone)
	for _, it := range items {
		shown += "|" + it.Text
		for _, c := range it.Children {
			shown += "," + c.Text
		}
	}
	for _, i := range t.Issues {
		shown += i.Key + i.Status.Name
	}
	shown += fmt.Sprint(t.Events(), t.Origins(), t.Priorities())
	for c := range v.app.conversations() { // the sessions of tasks
		shown += c.S.ID + c.taskShown
	}
	// The task of the tab that shows is marked.
	was := v.current
	v.current = ""
	if v.win != nil {
		if c := v.win.current(); c != nil {
			v.current = v.list.TaskOf(c.S.ID)
		}
	}
	shown += "@" + v.current
	if shown == v.shown {
		return
	}
	v.shown = shown
	v.currentRow = nil

	at, typing := v.scroll.VAdjustment().Value(), v.composer != nil && v.composer.StateFlags()&gtk.StateFlagFocusWithin != 0
	if v.body.StateFlags()&gtk.StateFlagFocusWithin != 0 {
		v.Focus() // its widget goes away
	}
	opened := v.composer == nil && v.composing != ""
	v.composer = nil
	v.themes, v.here, v.went, v.navNames, v.navCounts, v.navGo = nil, nil, -1, nil, nil, nil
	for _, b := range []*gtk.Box{v.body, v.nav} {
		for c := b.FirstChild(); c != nil; c = b.FirstChild() {
			b.Remove(c)
			takeApart(c)
		}
	}
	// What Claude asks or checks about a task goes with the task, in a frame under it. What
	// is about no task shown goes at the top.
	type ask struct {
		item string
		make func(framed bool) gtk.Widgetter
	}
	var asks []ask
	for _, k := range checks {
		asks = append(asks, ask{v.taskOfAsk(items, k.ID, k.About), func(f bool) gtk.Widgetter { return v.check(k, f) }})
	}
	for _, q := range questions {
		asks = append(asks, ask{v.taskOfAsk(items, "", q.About), func(f bool) gtk.Widgetter { return v.question(q, f) }})
	}
	v.asks, v.placed = map[string][]func() gtk.Widgetter{}, map[string]bool{}
	for _, a := range asks {
		if a.item != "" {
			v.asks[a.item] = append(v.asks[a.item], func() gtk.Widgetter { return a.make(true) })
		}
	}
	type part struct {
		w     gtk.Widgetter
		name  string
		count int
	}
	var parts []part
	var loose []*todo.Item // top-level items without subitems go together, without a heading
	flush := func() {
		if len(loose) > 0 {
			parts = append(parts, part{v.theme(nil, loose), "", 0})
			loose = nil
		}
	}
	for _, it := range items {
		if len(it.Children) == 0 {
			loose = append(loose, it)
			continue
		}
		flush()
		name, _, _ := strings.Cut(it.Text, " - ")
		parts = append(parts, part{v.theme(it, it.Children), capital(name), it.Open()})
	}
	flush()
	top := 0
	box := vbox(0, "todo-asks")
	for _, a := range asks {
		if !v.placed[a.item] {
			box.Append(a.make(false))
			top++
		}
	}
	if top > 0 {
		v.body.Append(box)
		v.addNav(box, "Needs you", top)
	}
	if n := len(t.State.Changes); n > 0 && len(terms) == 0 {
		box := vbox(4)
		box.SetMarginStart(18)
		box.SetMarginTop(6)
		for _, line := range t.State.Changes {
			box.Append(wrapped(line, "todo-quiet"))
		}
		title := fmt.Sprintf("%d changes in the last update", n)
		if n == 1 {
			title = "1 change in the last update"
		}
		v.body.Append(fold(title, box))
	}
	for _, p := range parts {
		v.body.Append(p.w)
		if p.name != "" {
			v.addNav(p.w, p.name, p.count)
		}
	}
	if len(closed) > 0 {
		box := v.closedBox(closed)
		v.body.Append(box)
		v.addNav(box, "Closed", len(closed))
	}
	if len(items) == 0 && len(closed) == 0 {
		empty := "Nothing here yet. Claude makes the list at the first update."
		if len(terms) > 0 {
			empty = "Nothing found"
		} else if all > 0 {
			empty = "Everything is done"
		}
		l := gtk.NewLabel(empty)
		l.AddCSSClass("dim-label")
		l.SetMarginTop(40)
		v.body.Append(l)
	}
	if v.composer != nil && (typing || opened) {
		v.composer.GrabFocusWithoutSelecting()
		v.composer.SetPosition(-1)
	}
	cur := v.currentRow
	if v.current == was {
		cur = nil // it is shown where it was: the list stays put
	}
	for _, ms := range []uint{1, 60} { // once the new list is laid out
		after(ms, func() bool {
			v.scroll.VAdjustment().SetValue(at)
			if page, ok := v.scroll.Child().(*gtk.Viewport); ok && opened && v.composer != nil {
				page.ScrollTo(v.composer, nil)
			} else if ok && cur != nil && ms == 60 { // another tab's task: into sight
				page.ScrollTo(cur, nil)
			}
			v.showPlace()
			return false
		})
	}
}

func fold(title string, child gtk.Widgetter) *gtk.Expander {
	e := gtk.NewExpander(title)
	e.AddCSSClass("todo-changes")
	e.SetChild(child)
	return e
}

func matches(text string, terms []string) bool {
	text = strings.ToLower(text)
	return !slices.ContainsFunc(terms, func(t string) bool { return !strings.Contains(text, t) })
}

// filter leaves what matches. A task is also found by its theme, its Jira task's title, and
// who it is from and through what.
func (v *todoView) filter(items []*todo.Item, path string, terms []string, origins map[string]todo.Origin) (out []*todo.Item) {
	for _, it := range items {
		path := path + " " + it.Text
		for _, k := range todo.Key.FindAllString(it.Text, -1) {
			if i := v.issue(k); i != nil {
				path += " " + i.Summary
			}
		}
		o := origins[it.ID]
		if matches(path+" "+o.Who+" "+o.Via, terms) {
			out = append(out, it)
		} else if sub := v.filter(it.Children, path, terms, origins); len(sub) > 0 {
			c := *it
			c.Children = sub
			out = append(out, &c)
		}
	}
	return out
}

// openOnly leaves out done items, and themes that have nothing open.
func openOnly(items []*todo.Item) (out []*todo.Item) {
	for _, it := range items {
		if it.Done || it.Depth == 0 && len(it.Children) > 0 && it.Open() == 0 {
			continue
		}
		c := *it
		c.Children = openOnly(it.Children)
		out = append(out, &c)
	}
	return out
}

func (v *todoView) issue(key string) *todo.Issue {
	if i := slices.IndexFunc(v.list.Issues, func(i todo.Issue) bool { return i.Key == key }); i >= 0 {
		return &v.list.Issues[i]
	}
	return nil
}

// --- the navigation --------------------------------------------------------------------

func (v *todoView) addNav(theme gtk.Widgetter, name string, count int) {
	l := label(name)
	l.SetHExpand(true)
	l.SetEllipsize(pango.EllipsizeEnd)
	l.SetTooltipText(name)
	line := hbox(8)
	line.Append(l)
	line.Append(label(fmt.Sprint(count), "numeric", "todo-nav-count"))
	b := gtk.NewButton()
	b.AddCSSClass("flat")
	b.SetChild(line)
	i := len(v.themes)
	goThere := func() {
		// A theme near the end can't come to the top of the page; it is marked all the same.
		adj := v.scroll.VAdjustment()
		to := max(adj.Lower(), min(v.top(theme)-12, adj.Upper()-adj.PageSize()))
		v.went, v.wentAt = i, to
		adj.SetValue(to)
		v.showPlace()
	}
	b.ConnectClicked(goThere)
	v.navGo = append(v.navGo, goThere)
	v.themes = append(v.themes, theme)
	v.here = append(v.here, b)
	v.navNames, v.navCounts = append(v.navNames, name), append(v.navCounts, count)
	v.nav.Append(b)
}

// top is where the scrolled page has this theme.
func (v *todoView) top(theme gtk.Widgetter) float64 {
	p, ok := gtk.BaseWidget(theme).ComputePoint(v.body, graphene.NewPointAlloc().Init(0, 0))
	q, ok2 := v.body.ComputePoint(v.scroll, graphene.NewPointAlloc().Init(0, 0))
	if !ok || !ok2 {
		return 0
	}
	return v.scroll.VAdjustment().Value() + float64(p.Y()+q.Y())
}

// showPlace marks the theme that the page is at.
func (v *todoView) showPlace() {
	at, here := v.scroll.VAdjustment().Value(), 0
	for i, t := range v.themes {
		if v.top(t) <= at+60 {
			here = i
		}
	}
	if v.went >= 0 && v.went < len(v.themes) && math.Abs(at-v.wentAt) < 1 {
		here = v.went
	} else {
		v.went = -1 // the page moved on
	}
	for i, b := range v.here {
		if i == here {
			b.AddCSSClass("here")
		} else {
			b.RemoveCSSClass("here")
		}
	}
}

// --- themes and tasks ------------------------------------------------------------------

func (v *todoView) heading(name, note string, folded bool, count int, click func()) (*gtk.Box, *gtk.Button) {
	titles := vbox(0)
	titles.SetHExpand(true)
	// One line at most; all of it on hover.
	title := label(capital(name), "todo-name")
	title.SetXAlign(0)
	title.SetEllipsize(pango.EllipsizeEnd)
	title.SetTooltipText(capital(name))
	titles.Append(title)
	if note != "" {
		titles.Append(wrapped(note, "todo-quiet"))
	}
	arrow := gtk.NewImageFromIconName("pan-down-symbolic")
	if folded {
		arrow.SetFromIconName("pan-end-symbolic")
	}
	arrow.AddCSSClass("todo-fold")
	arrow.SetVAlign(gtk.AlignStart)
	n := label(fmt.Sprint(count), "todo-quiet", "numeric")
	n.SetVAlign(gtk.AlignStart)
	line := hbox(6)
	line.Append(titles)
	line.Append(arrow)
	line.Append(n)
	b := gtk.NewButton()
	b.SetCSSClasses([]string{"flat", "todo-head"})
	b.SetHExpand(true)
	b.SetChild(line)
	b.ConnectClicked(click)
	top := hbox(0, "todo-top")
	top.Append(b)
	return top, b
}

func (v *todoView) theme(it *todo.Item, items []*todo.Item) *gtk.Box {
	box, name := vbox(0, "todo-theme"), ""
	if it == nil {
		box.AddCSSClass("todo-loose") // no heading: a line, not a heading's gap, sets it apart
	} else {
		var note string
		name, note, _ = strings.Cut(it.Text, " - ")
		links := v.links(note)
		if len(links) > 0 && todo.Key.ReplaceAllString(note, "") == "" {
			note = "" // nothing but its Jira task, which gets a button
		}
		folded := slices.Contains(v.list.State.Collapsed, name) && !v.searching()
		open := 0
		for _, i := range items {
			if !i.Done {
				open++
			}
		}
		top, _ := v.heading(name, note, folded, open, func() {
			// A double click (which folds it and opens it again) starts a session for all its
			// tasks. The button takes the clicks, and the list is drawn anew after each.
			if now := time.Now(); v.headClicked == name && now.Sub(v.headAt) < doubleClick() {
				v.headClicked = ""
				theme := it
				v.later(func() { v.app.startWork(v, theme, v.brief(theme, "")+"\n\nWhat should I do first?", false); v.render() })
			} else {
				v.headClicked, v.headAt = name, now
			}
			list := &v.list.State.Collapsed
			if i := slices.Index(*list, name); i >= 0 {
				*list = slices.Delete(*list, i, i+1)
			} else {
				*list = append(*list, name)
			}
			v.later(v.list.SaveView)
		})
		if len(links) > 0 {
			top.Append(column(links))
		}
		if dot := v.sessionDot(it); dot != nil {
			dot.SetVAlign(gtk.AlignCenter)
			top.Append(dot)
		}
		if chip := priorityChip(v.list.Priorities()[it.ID]); chip != nil {
			chip.SetVAlign(gtk.AlignCenter)
			chip.AddCSSClass("todo-prio-head")
			top.Prepend(chip)
		}
		theme := it
		menu := gtk.NewGestureClick() // a right click: its priority
		menu.SetButton(3)
		menu.ConnectPressed(func(_ int, x, y float64) {
			pop, items := gtk.NewPopover(), vbox(0, "split-menu")
			pop.SetHasArrow(false)
			items.Append(label("Priority", "dim-label", "caption-heading", "menu-heading"))
			items.Append(v.priorityRow(theme, pop.Popdown))
			pop.SetChild(items)
			pop.SetParent(top)
			at := gdk.NewRectangle(int(x), int(y), 1, 1)
			pop.SetPointingTo(&at)
			pop.ConnectClosed(func() { idle(pop.Unparent) })
			pop.Popup()
		})
		top.AddController(menu)
		v.dragTask(top, theme, "")
		box.Append(top)
		if folded {
			return box
		}
	}
	events := v.list.Events()
	ready := func(it *todo.Item) bool { e, ok := events[it.ID]; return ok && !e.Waiting() && !it.Done }
	items = append(slices.DeleteFunc(slices.Clone(items), func(it *todo.Item) bool { return !ready(it) }),
		slices.DeleteFunc(slices.Clone(items), ready)...) // a task whose event happened: on top
	for _, i := range items {
		v.rows(box, i, name, 0)
	}
	return box
}

// column puts the links of a row one under the other.
func column(links []gtk.Widgetter) *gtk.Box {
	box := vbox(0)
	box.SetVAlign(gtk.AlignStart)
	for _, l := range links {
		gtk.BaseWidget(l).SetHAlign(gtk.AlignEnd)
		box.Append(l)
	}
	return box
}

// linkRow puts a task's Jira tasks and merge requests side by side, on more lines if need be.
func linkRow(links []gtk.Widgetter) *gtk.FlowBox {
	f := gtk.NewFlowBox()
	f.SetSelectionMode(gtk.SelectionNone)
	f.SetHomogeneous(false)
	f.SetMaxChildrenPerLine(30)
	f.SetColumnSpacing(2)
	f.SetRowSpacing(0)
	f.SetHAlign(gtk.AlignStart)
	f.AddCSSClass("todo-links")
	for _, l := range links {
		f.Append(l)
	}
	return f
}

func tickBox(on bool, tip string, f func()) *gtk.CheckButton {
	b := gtk.NewCheckButton()
	b.SetActive(on)
	b.SetVAlign(gtk.AlignStart)
	b.SetTooltipText(tip)
	b.ConnectToggled(f)
	return b
}

var urlRE = regexp.MustCompile(`https?://[^\s<>"]+[^\s<>".,;:)]`)

func urlMarkup(text string) string {
	out, at := "", 0
	for _, m := range urlRE.FindAllStringIndex(text, -1) {
		u := markdown.Escape(text[m[0]:m[1]])
		out += markdown.Escape(text[at:m[0]]) + `<a href="` + u + `">` + u + "</a>"
		at = m[1]
	}
	return out + markdown.Escape(text[at:])
}

var (
	keyAtEnd = regexp.MustCompile(`\s+[-–—]\s+` + todo.Key.String() + `$`)
	dashes   = regexp.MustCompile(`\s+[-–—](\s+[-–—]\s)`)
	dashEnd  = regexp.MustCompile(`[\s,]+[-–—]?\s*$`)
)

// bare is a task's text without the merge requests and Jira keys that are shown as buttons.
func bare(text string) string {
	if todo.MR.MatchString(text) {
		text = dashes.ReplaceAllString(strings.Join(strings.Fields(todo.MR.ReplaceAllString(text, " ")), " "), "$1")
	}
	for keyAtEnd.MatchString(text) {
		text = keyAtEnd.ReplaceAllString(text, "")
	}
	return dashEnd.ReplaceAllString(text, "")
}

// links are the buttons for a text's Jira tasks and merge requests.
func (v *todoView) links(text string) (out []gtk.Widgetter) {
	seen := map[string]bool{}
	button := func(icon, name, tip, url string) {
		if seen[name] {
			return
		}
		seen[name] = true
		line := hbox(5)
		if icon != "" {
			i := gtk.NewImageFromIconName(icon)
			i.SetPixelSize(11)
			line.Append(i)
		}
		line.Append(label(name))
		b := gtk.NewButton()
		b.SetCSSClasses([]string{"flat", "todo-key"})
		b.SetVAlign(gtk.AlignStart)
		b.SetTooltipText(tip)
		b.SetChild(line)
		b.SetSensitive(url != "")
		b.ConnectClicked(func() { v.openURL(url) })
		out = append(out, b)
	}
	for _, key := range todo.Key.FindAllString(todo.MR.ReplaceAllString(text, " "), -1) {
		if i := v.issue(key); i != nil {
			icon := map[string]string{"new": "ct-task-new", "done": "ct-task-done"}[v.list.Stage(*i)]
			if icon == "" {
				icon = "ct-task-started"
			}
			button(icon, key, i.Summary+"\n"+i.Status.Name+" · open in the browser", i.URL)
		} else if strings.HasSuffix(strings.TrimSpace(todo.MR.ReplaceAllString(text, " ")), key) { // finished, or someone else's
			url := ""
			for _, i := range v.list.Issues {
				if at := strings.LastIndex(i.URL, "/"); at > 0 {
					url = i.URL[:at+1] + key
				}
			}
			button("", key, "Open in the browser", url)
		}
	}
	for _, m := range todo.MR.FindAllStringSubmatch(text, -1) {
		name := m[1] + "!" + m[2]
		mr, icon := v.list.State.MRs[name], ""
		state := map[string]string{"opened": "Open", "merged": "Merged", "closed": "Closed"}[mr.State]
		if state != "" {
			icon = "ct-mr-" + mr.State
		}
		if mr.Draft && mr.State == "opened" {
			state = "Draft"
		}
		button(icon, m[1][strings.LastIndex(m[1], "/")+1:]+" !"+m[2], strings.TrimSpace(mr.Title+"\n"+strings.TrimPrefix(state+" · "+name, " · ")), m[0])
	}
	return out
}

func (v *todoView) rows(box *gtk.Box, it *todo.Item, theme string, level int) {
	row := hbox(10, "todo-row")
	row.SetMarginStart(24 * level)
	if level > 0 {
		row.AddCSSClass("todo-sub")
	}
	tip := "Done"
	if it.Done {
		row.AddCSSClass("todo-done")
		tip = "Not done after all"
	}
	row.Append(tickBox(it.Done, tip, func() { v.later(func() { v.list.Toggle(it, theme) }) }))
	title, details := todo.Split(it.Text)
	text := vbox(2)
	text.SetHExpand(true)
	text.SetVAlign(gtk.AlignStart)
	l := wrapped("")
	l.SetMarkup(urlMarkup(capital(bare(title))))
	l.ConnectActivateLink(func(uri string) bool { openLink(uri, l); return true })
	if chip := priorityChip(v.list.Priorities()[it.ID]); chip != nil {
		line := hbox(6)
		chip.SetVAlign(gtk.AlignStart)
		l.SetHExpand(true)
		line.Append(chip)
		line.Append(l)
		text.Append(line)
	} else {
		text.Append(l)
	}
	if details = bare(details); details != "" {
		// Less to see than the title: smaller, dimmer, two lines at most (all of it on hover).
		d := wrapped("", "todo-more")
		d.SetMarkup(urlMarkup(capital(details)))
		d.SetLines(2)
		d.SetEllipsize(pango.EllipsizeEnd)
		d.SetTooltipText(capital(details))
		d.ConnectActivateLink(func(uri string) bool { openLink(uri, d); return true })
		text.Append(d)
	}
	if o := v.list.Origins()[it.ID]; o.Label() != "" {
		f := label("", "todo-more", "todo-origin")
		f.SetEllipsize(pango.EllipsizeEnd)
		f.SetXAlign(0)
		if o.Link != "" { // a click opens where it came from
			f.SetMarkup(`<a href="` + markdown.Escape(o.Link) + `">` + markdown.Escape(o.Label()) + `</a>`)
			f.ConnectActivateLink(func(uri string) bool { openLink(uri, f); return true })
			f.SetTooltipText("Who asked for it, and how: " + o.Link)
		} else {
			f.SetText(o.Label())
			f.SetTooltipText("Who asked for it, and how")
		}
		text.Append(f)
	}
	if links := v.links(it.Text); len(links) > 0 { // under the task, a line of their own
		text.Append(linkRow(links))
	}
	if e, ok := v.list.Events()[it.ID]; ok && !it.Done {
		text.Append(v.eventLine(it, e))
		if !e.Waiting() {
			row.AddCSSClass("todo-ready")
		}
	}
	if why, at := v.list.NotDoneWhy(it); why != "" {
		n := label("✗ "+why, "todo-more", "todo-not-done")
		n.SetEllipsize(pango.EllipsizeEnd)
		n.SetXAlign(0)
		n.SetTooltipText("Not done (checked " + at.Format("Mon 2 Jan") + "): " + why + "\nClick to check again; else a session checks after a day.")
		click := gtk.NewGestureClick()
		click.ConnectReleased(func(int, float64, float64) {
			if !v.list.Checking(it) { // once, also on a double click
				v.later(func() { v.startCheck(v.list.ResolveNow(it, time.Now())) })
			}
		})
		n.AddController(click)
		n.SetCursorFromName("pointer")
		text.Append(n)
	}
	row.Append(text)
	folded := false
	if subs, ok := v.subs[it.ID]; ok && it.ID != "" {
		// Its subtasks: how many are done (also those not shown), and a click folds them away.
		key := "^" + it.ID
		folded = slices.Contains(v.list.State.Collapsed, key) && !v.searching()
		done, all := subs[0], subs[1]
		icon := "pan-down-symbolic"
		if folded {
			icon = "pan-end-symbolic"
		}
		in := hbox(2)
		in.Append(label(fmt.Sprintf("%d/%d", done, all), "numeric"))
		in.Append(gtk.NewImageFromIconName(icon))
		b := gtk.NewButton()
		b.SetChild(in)
		b.AddCSSClass("flat")
		b.AddCSSClass("todo-subs")
		b.SetVAlign(gtk.AlignStart)
		b.SetTooltipText(map[bool]string{false: "Subtasks done; click to hide them", true: "Subtasks done; click to show them"}[folded])
		b.ConnectClicked(func() {
			list := &v.list.State.Collapsed
			if i := slices.Index(*list, key); i >= 0 {
				*list = slices.Delete(*list, i, i+1)
			} else {
				*list = append(*list, key)
			}
			v.later(v.list.SaveView)
		})
		row.Append(b)
	}
	full := it.Text
	if theme != "" {
		full = theme + ": " + it.Text
	}
	startNow := func() {
		v.composing = ""
		v.later(func() { v.app.startWork(v, it, v.brief(it, theme)+"\n\nWhat should I do next?", false); v.render() })
	}
	compose := func() {
		if v.composing == full {
			v.composing = ""
		} else {
			v.composing = full
			v.composer = nil
			v.toComposer = true
		}
		v.redraw()
	}
	if dot := v.sessionDot(it); dot != nil {
		dot.SetVAlign(gtk.AlignStart)
		row.Append(dot)
	}
	if todo.CanResolve(it) {
		// A task with a Jira task or an MR: a hidden session checks whether it is done. Other
		// tasks have none (the menu starts a session for any). While it checks, a spinner; when
		// it found the task not done, a button that checks again.
		why, _ := v.list.NotDoneWhy(it)
		var start gtk.Widgetter
		switch {
		case v.list.Checking(it):
			s := gtk.NewSpinner()
			s.Start()
			s.SetTooltipText("Checking whether this is done…")
			s.AddCSSClass("todo-checking")
			s.SetVAlign(gtk.AlignStart)
			start = s
		case why != "":
			b := iconButton("emblem-important-symbolic", "Not done: "+why+"\nClick to check again (a double click on the task starts a session for it)",
				func() { v.later(func() { v.startCheck(v.list.ResolveNow(it, time.Now())) }) })
			b.AddCSSClass("todo-go")
			b.AddCSSClass("todo-not-done-go")
			b.SetVAlign(gtk.AlignStart)
			start = b
		default:
			b := iconButton("media-playback-start-symbolic", "Check whether this is done: deployed, working and done in Jira (in the background)",
				func() { v.later(func() { v.startCheck(v.list.ResolveNow(it, time.Now())) }) })
			b.AddCSSClass("todo-go")
			b.SetVAlign(gtk.AlignStart)
			start = b
		}
		row.Append(start)
	}
	// A double click starts a session for it at once, without asking for details.
	twice := gtk.NewGestureClick()
	twice.SetButton(1)
	twice.ConnectPressed(func(n int, _, _ float64) {
		if n == 2 {
			twice.SetState(gtk.EventSequenceClaimed)
			startNow()
		}
	})
	row.AddController(twice)
	menu := gtk.NewGestureClick()
	menu.SetButton(3)
	menu.ConnectPressed(func(_ int, x, y float64) {
		menu.SetState(gtk.EventSequenceClaimed)
		v.taskMenu(row, x, y, it, theme, compose)
	})
	row.AddController(menu)
	v.dragTask(row, it, theme)
	if asks := v.asks[it.ID]; v.composing == full || it.ID != "" && len(asks) > 0 {
		// The task and what Claude asks about it, checks for it or starts on it are one
		// frame, the task at its top.
		frame := vbox(0, "todo-framed")
		frame.SetMarginStart(24 * level)
		row.SetMarginStart(0)
		frame.Append(row)
		if it.ID != "" {
			v.placed[it.ID] = true
		}
		for _, f := range asks {
			frame.Append(f())
		}
		if v.composing == full {
			frame.Append(v.composerBox(it, full, v.brief(it, theme), 0))
		}
		box.Append(frame)
		if v.composing == full && v.toComposer { // just opened: the frame goes to the top of the list
			v.toComposer = false
			after(60, func() bool {
				adj := v.scroll.VAdjustment()
				adj.SetValue(math.Max(0, v.top(frame)-12))
				return false
			})
		}
	} else {
		box.Append(row)
	}
	if it.ID != "" && it.ID == v.current {
		mark := gtk.Widgetter(row)
		if p := row.Parent(); p != nil && gtk.BaseWidget(p).HasCSSClass("todo-framed") {
			mark = p
		}
		gtk.BaseWidget(mark).AddCSSClass("todo-current")
		v.currentRow = mark
	}
	if folded {
		return
	}
	for _, c := range it.Children {
		v.rows(box, c, full, level+1)
	}
}

// idOf is " ^k3f9", the item's ID as the Terminus MCP's tools know it; "" if it has none.
func idOf(it *todo.Item) string {
	if it.ID == "" {
		return ""
	}
	return " ^" + it.ID
}

// brief is what a session started for a task is told.
func (v *todoView) brief(it *todo.Item, theme string) string {
	var out []string
	var subs func(it *todo.Item, depth int)
	subs = func(it *todo.Item, depth int) {
		for _, c := range it.Children {
			line := strings.Repeat("  ", depth) + "- " + c.Text + idOf(c)
			if c.Done {
				line += " (done)"
			}
			out = append(out, line)
			subs(c, depth+1)
		}
	}
	// All of them, also those that aren't shown.
	var find func(items []*todo.Item) *todo.Item
	find = func(items []*todo.Item) *todo.Item {
		for _, i := range items {
			if i.Line == it.Line && i.Text == it.Text {
				return i
			}
			if f := find(i.Children); f != nil {
				return f
			}
		}
		return nil
	}
	if whole := find(todo.Parse(v.list.Text())); whole != nil {
		it = whole
	}
	whole := theme == "" && it.Depth == 0 && len(it.Children) > 0 // a theme, with all its tasks
	switch {
	case whole:
		out = append(out, "Work on the tasks of the theme"+idOf(it)+" from my to-do list: "+it.Text, "Its tasks:")
		subs(it, 0)
	default:
		out = append(out, "Work on the task"+idOf(it)+" from my to-do list: "+it.Text)
		if theme != "" {
			out = append(out, "It is under: "+theme)
		}
		if len(it.Children) > 0 {
			out = append(out, "Its subitems:")
			subs(it, 0)
		}
	}
	if why, at := v.list.NotDoneWhy(it); why != "" {
		out = append(out, "A check on "+at.Format("2 Jan")+" found it not done yet: "+why)
	}
	text := it.Text
	if whole {
		var all []string // the Jira tasks of all of them
		var walk func([]*todo.Item)
		walk = func(items []*todo.Item) {
			for _, c := range items {
				all = append(all, c.Text)
				walk(c.Children)
			}
		}
		walk([]*todo.Item{it})
		text = strings.Join(all, "\n")
	}
	for _, key := range slices.Compact(slices.Sorted(slices.Values(todo.Key.FindAllString(text, -1)))) {
		if i := v.issue(key); i != nil {
			out = append(out, fmt.Sprintf("Jira %s: %s (%s)", key, i.Summary, i.URL))
		}
	}
	return strings.Join(out, "\n")
}

// draft is a field whose text stays when the list is drawn again.
func (v *todoView) draft(key, hint string, css string, f func(text string)) *gtk.Entry {
	e := gtk.NewEntry()
	e.SetPlaceholderText(hint)
	e.SetText(v.drafts[key])
	e.AddCSSClass(css)
	e.ConnectChanged(func() { v.drafts[key] = e.Text() })
	e.ConnectActivate(func() { f(strings.TrimSpace(e.Text())) })
	return e
}

func (v *todoView) composerBox(it *todo.Item, full, brief string, margin int) *gtk.Box {
	start := func(details string) {
		delete(v.drafts, full)
		v.composing = ""
		if details != "" {
			brief += "\n\n" + details
		}
		v.app.startWork(v, it, brief+"\n\nWhat should I do next?", true)
		v.redraw()
	}
	v.composer = v.draft(full, "Add details for Claude (optional)", "todo-details", start)
	v.composer.SetHExpand(true)
	v.composer.SetWidthChars(10)
	v.composer.SetTooltipText(brief)
	keys := gtk.NewEventControllerKey()
	keys.ConnectKeyPressed(func(key, _ uint, _ gdk.ModifierType) bool {
		if key == gdk.KEY_Escape {
			v.composing = ""
			v.redraw()
			return true
		}
		return false
	})
	v.composer.AddController(keys)
	entry := v.composer
	b := gtk.NewButtonWithLabel("Start Session")
	b.SetCSSClasses([]string{"pill", "todo-run"})
	b.SetVAlign(gtk.AlignCenter)
	b.ConnectClicked(func() { start(strings.TrimSpace(entry.Text())) })
	box := hbox(8)
	box.SetMarginStart(margin + 24)
	box.SetMarginTop(4)
	box.SetMarginBottom(8)
	box.Append(v.composer)
	box.Append(b)
	return box
}

func (v *todoView) taskMenu(row *gtk.Box, x, y float64, it *todo.Item, theme string, compose func()) {
	pop, box := gtk.NewPopover(), vbox(0, "split-menu")
	pop.SetHasArrow(false)
	item := func(text string, f func()) {
		l := label(text)
		l.SetEllipsize(pango.EllipsizeEnd)
		l.SetMaxWidthChars(50)
		b := gtk.NewButton()
		b.AddCSSClass("flat")
		b.SetChild(l)
		b.ConnectClicked(func() { pop.Popdown(); f() })
		box.Append(b)
	}
	box.Append(v.priorityRow(it, pop.Popdown))
	box.Append(separator())
	item("Edit…", func() { v.askEdit(it, theme) })
	if it.ID != "" {
		item("Add Subtask…", func() { v.askSub(it) })
	}
	item("History…", func() { v.showHistory(it) })
	item("Copy", func() { copyText(v, it.Text) })
	item("Start a Session for This", compose)
	e, waits := v.list.Events()[it.ID]
	item("Wait For…", func() { v.askEvent(it, e) })
	if waits && e.ToCheck() && !it.Done {
		item("Check If It Happened", func() { v.startCheck(v.list.EventCheck(it, e)) })
	}
	if waits {
		item("Stop Waiting", func() { v.list.ClearEvent(it.ID) })
	}
	if todo.CanResolve(it) {
		// What the app does by itself for a task once its MRs are merged, now. It runs hidden,
		// with its card in the list; the task is ticked, or says why it is not done.
		item("Check If It's Done", func() { v.startCheck(v.list.ResolveNow(it, time.Now())) })
	}
	first := true
	for _, w := range v.app.windows {
		for _, c := range w.conversations() {
			if c.S.Out == nil {
				continue // it was not opened yet
			}
			if first {
				first = false
				box.Append(separator())
				box.Append(label("Send to", "dim-label", "caption-heading", "menu-heading"))
			}
			name := c.Label()
			if w.project != nil {
				name += " · " + w.project.Label()
			}
			item(name, func() {
				if c.S.Out != nil && !c.closed {
					c.send(v.brief(it, theme))
					v.app.focus(c)
				}
			})
		}
	}
	pop.SetChild(box)
	pop.SetParent(v)
	if p, ok := row.ComputePoint(v, graphene.NewPointAlloc().Init(float32(x), float32(y))); ok {
		at := gdk.NewRectangle(int(p.X()), int(p.Y()), 1, 1)
		pop.SetPointingTo(&at)
	}
	pop.ConnectClosed(func() { idle(pop.Unparent) })
	pop.Popup()
}

// closedBox is what was finished in the last days; its tick puts a thing back on the list.
func (v *todoView) closedBox(entries []todo.Entry) *gtk.Box {
	box := vbox(0, "todo-theme", "todo-closed")
	top, _ := v.heading("Closed in the last 7 days", "", !v.openClosed, len(entries), func() {
		v.openClosed = !v.openClosed
		v.redraw()
	})
	box.Append(top)
	if !v.openClosed && !v.searching() {
		return box
	}
	for _, e := range entries {
		row := hbox(10, "todo-row")
		row.Append(tickBox(true, "Put it back on the list", func() { v.later(func() { v.list.Reopen(e) }) }))
		l := wrapped("")
		theme := ""
		if e.Theme != "" {
			theme = `<span alpha="65%">` + markdown.Escape(capital(e.Theme)) + " · </span>"
		}
		l.SetMarkup(theme + urlMarkup(bare(e.Text)))
		l.ConnectActivateLink(func(uri string) bool { openLink(uri, l); return true })
		l.SetHExpand(true)
		l.SetVAlign(gtk.AlignStart)
		row.Append(l)
		if links := v.links(e.Text); len(links) > 0 {
			row.Append(column(links))
		}
		day := label(e.Time().Format("Mon"), "todo-quiet")
		day.SetVAlign(gtk.AlignStart)
		day.SetTooltipText(e.Time().Format("Monday, 2 January"))
		row.Append(day)
		box.Append(row)
	}
	return box
}

// --- questions -------------------------------------------------------------------------

func (v *todoView) question(q todo.Question, framed bool) *gtk.Box {
	box, top, texts := vbox(8, "todo-ask"), hbox(8), vbox(2)
	texts.SetHExpand(true)
	if q.About != "" && !framed { // in its task's frame the task says it
		texts.Append(wrapped(q.About, "todo-about"))
	}
	texts.Append(wrapped(q.Text))
	top.Append(texts)
	settle := func(how, said string) {
		delete(v.drafts, q.ID)
		v.later(func() { v.list.Settle(q, how, said) })
	}
	dismiss := iconButton("window-close-symbolic", "Dismiss: don't ask again", func() { settle("dismissed", "") })
	dismiss.AddCSSClass("todo-close")
	dismiss.SetVAlign(gtk.AlignStart)
	top.Append(dismiss)
	box.Append(top)
	buttons := adw.NewWrapBox()
	buttons.SetChildSpacing(6)
	buttons.SetLineSpacing(6)
	box.Append(buttons)
	if q.Kind == "run" {
		told := q.Told()
		b := gtk.NewButtonWithLabel(q.Label)
		b.SetCSSClasses([]string{"pill", "todo-run"})
		b.SetTooltipText("A session looks into it in the background, in the mode new tabs start in. It is told to only look and report")
		b.ConnectClicked(func() {
			delete(v.drafts, q.ID)
			v.later(func() { v.startCheck(q) })
		})
		buttons.Append(b)
		// All of it, so that the user knows what they approve.
		l := wrapped(told, "todo-quiet")
		l.SetSelectable(true)
		l.SetMarginStart(18)
		l.SetMarginTop(6)
		box.Append(fold("What it will be told", l))
		return box
	}
	for _, o := range q.Options {
		l := gtk.NewLabel(o)
		l.SetWrap(true)
		l.SetNaturalWrapMode(gtk.NaturalWrapNone)
		b := gtk.NewButton()
		b.SetCSSClasses([]string{"pill", "todo-option"})
		b.SetChild(l)
		b.ConnectClicked(func() { settle("answered", o) })
		buttons.Append(b)
	}
	e := v.draft(q.ID, "Something else…", "todo-other", func(text string) {
		if text != "" {
			settle("answered", text)
		}
	})
	e.SetWidthChars(16)
	buttons.Append(e)
	return box
}

// sessionDot shows that the session of a task (or a theme) is open: whether Claude works on it
// or waits for you. A click goes there. nil without one.
func (v *todoView) sessionDot(it *todo.Item) *gtk.Button {
	c := v.app.session(v.list.SessionOf(it.ID))
	if c == nil {
		return nil
	}
	st := c.taskState()
	tip := map[string]string{"working": "Claude is working on it", "waiting": "Its session waits for you", "open": "Its session is open"}[st]
	b := iconButton("media-record-symbolic", tip+"\nClick to go there", func() { v.app.focus(c) })
	b.AddCSSClass("todo-session")
	b.AddCSSClass("todo-session-" + st)
	return b
}

// startWork opens a session that works on a task (or a theme), in the window of the list's
// project. The task keeps it: unless fresh, its session goes on if it has one.
func (a *App) startWork(from *todoView, it *todo.Item, text string, fresh bool) {
	w := a.workWindow(from.list)
	if w == nil {
		w = from.win
	}
	if w == nil {
		return
	}
	w.Present()
	place := workPlace(from, w)
	if id := from.list.SessionOf(it.ID); id != "" && !fresh {
		if c := a.session(id); c != nil {
			a.focus(c)
			return
		}
		if path := claude.FindTranscript(id); path != "" {
			if i, err := claude.ReadInfo(path); err == nil && claude.IsDir(i.Cwd) {
				w.openSession(i, w.Account(), "", func(c *Conversation) {
					c.todoList = from.list.Target
					place(c)
				})
				return
			}
		}
	}
	c := NewConversation(newID(), cmp.Or(from.list.Folder, w.projectFolder(), claude.Home), w.Account(), "", false)
	c.todoList = from.list.Target
	from.list.LinkSession(it.ID, c.S.ID)
	c.first = text
	c.entry.set(text, true)
	place(c)
}

// workPlace puts a task's session in the pane used last.
func workPlace(from *todoView, w *Window) placer { return w.inTab }

// capital starts a theme with a capital letter, unless its first word is not a plain lowercase
// word: a name written otherwise ("iPhone"), or a file or a site ("go.mod", "ninozaur.com").
func capital(name string) string {
	word, _, _ := strings.Cut(name, " ")
	word = strings.TrimRight(word, ":,")
	if word == "" || strings.IndexFunc(word, func(r rune) bool { return !unicode.IsLower(r) && r != '-' }) >= 0 {
		return name
	}
	r, n := utf8.DecodeRuneInString(name)
	return string(unicode.ToUpper(r)) + name[n:]
}

// doubleClick is how soon a second click makes a double click.
func doubleClick() time.Duration {
	if s := gtk.SettingsGetDefault(); s != nil {
		if ms, ok := s.ObjectProperty("gtk-double-click-time").(int); ok && ms > 0 {
			return time.Duration(ms) * time.Millisecond
		}
	}
	return 400 * time.Millisecond
}

// withOthers puts the top-level tasks that have no theme together, in a theme of their own.
func withOthers(items []*todo.Item) []*todo.Item {
	var out, loose []*todo.Item
	at := -1
	for _, it := range items {
		if len(it.Children) > 0 {
			out = append(out, it)
			continue
		}
		if at < 0 {
			at = len(out)
		}
		loose = append(loose, it)
	}
	if len(loose) == 0 {
		return items
	}
	others := &todo.Item{Text: "Other tasks", Line: -1, Children: loose}
	return slices.Insert(out, at, others)
}

// --- events: what a task waits for ----------------------------------------------------------

// eventLine says what a task waits for, or that it happened (with a button to say it was seen).
func (v *todoView) eventLine(it *todo.Item, e todo.Event) *gtk.Box {
	line := hbox(4)
	var text, tip string
	switch {
	case !e.Waiting() && !e.ToCheck() && e.At.IsZero():
		text = "✓ " + e.Label()
		tip = "The task it waited for is done. ✕ when you have seen it."
	case !e.Waiting() && !e.ToCheck():
		text = "⏰ " + e.Label()
		tip = "The time it waited for came. ✕ when you have seen it."
	case !e.Waiting():
		text = "✓ " + e.Label()
		tip = "Happened (found " + e.Happened.Format("Mon 15:04") + ")"
		if e.Note != "" {
			tip += ": " + e.Note
		}
		tip += "\n✕ when you have seen it."
	case e.Email != "":
		text = "✉ " + e.Label()
		tip = "Waits for a reply: a session looks in your email every half hour (the task's menu looks now)."
		switch {
		case v.list.CheckingEvent(it):
			text += " · checking…"
		case !e.Checked.IsZero():
			tip += "\nChecked " + e.Checked.Format("Mon 15:04")
			if e.Note != "" {
				tip += ": " + e.Note
			}
		}
	case e.What != "":
		text = "🚀 " + e.Label()
		tip = "Waits for it: a session checks every half hour (the task's menu checks now)."
		switch {
		case v.list.CheckingEvent(it):
			text += " · checking…"
		case !e.Checked.IsZero():
			tip += "\nChecked " + e.Checked.Format("Mon 15:04")
			if e.Note != "" {
				tip += ": " + e.Note
			}
		}
	case e.At.IsZero():
		text = "⏳ " + e.Label()
		tip = "Waits for that task: you are told when it is ticked."
	default:
		text = "⏰ " + e.Label()
		tip = "Waits for this time: you are told when it comes."
	}
	l := label(text, "todo-more", "todo-event")
	l.SetEllipsize(pango.EllipsizeEnd)
	l.SetXAlign(0)
	l.SetTooltipText(tip)
	l.SetHExpand(true)
	line.Append(l)
	if !e.Waiting() {
		l.AddCSSClass("todo-event-happened")
		b := iconButton("window-close-symbolic", "Seen: the task no longer shows it", func() { v.later(func() { v.list.ClearEvent(it.ID) }) })
		b.AddCSSClass("todo-go")
		b.SetVAlign(gtk.AlignStart)
		line.Append(b)
	}
	return line
}

// askEvent asks what a task waits for: a time, something to check, or both.
func (v *todoView) askEvent(it *todo.Item, e todo.Event) {
	title, _ := todo.Split(it.Text)
	when, what := gtk.NewEntry(), gtk.NewEntry()
	when.SetPlaceholderText("A time: 2026-12-16 09:00, 16.12, 09:00")
	what.SetPlaceholderText("Or something to check: odyssey-go 1.10.0 on prod")
	if !e.At.IsZero() {
		when.SetText(e.At.Format("2006-01-02 15:04"))
	}
	what.SetText(e.What)
	email := gtk.NewEntry()
	email.SetPlaceholderText("Or a reply to an email: its subject, who, when, or its link")
	email.SetText(e.Email)
	for _, f := range []*gtk.Entry{when, what, email} {
		f.SetActivatesDefault(true)
	}
	fail := wrapped("", "error")
	fail.SetVisible(false)
	// Or another task, to be done first: the open ones, by their titles.
	ids, names := []string{""}, []string{"No other task first"}
	var walk func(items []*todo.Item, theme string)
	walk = func(items []*todo.Item, theme string) {
		for _, o := range items {
			if !o.Done && o.ID != "" && o.ID != it.ID && len(o.Children) == 0 {
				t, _ := todo.Split(o.Text)
				if theme != "" {
					t = theme + ": " + t
				}
				ids, names = append(ids, o.ID), append(names, "After: "+bare(t))
			}
			name := theme
			if len(o.Children) > 0 && o.Depth == 0 {
				name, _ = todo.Split(o.Text)
			}
			walk(o.Children, name)
		}
	}
	walk(todo.Parse(v.list.Text()), "")
	after := gtk.NewDropDownFromStrings(names)
	if i := slices.Index(ids, e.After); i > 0 {
		after.SetSelected(uint(i))
	}
	after.SetTooltipText("A task to be done first: you are told when it is ticked")
	box := vbox(8)
	box.Append(when)
	box.Append(what)
	box.Append(email)
	box.Append(after)
	box.Append(fail)
	d := adw.NewAlertDialog("Wait For…", title+"\n\nYou are told when it happens. A time is watched by the app, and so is a task to be done first; something to check, or a reply to an email, is looked into every half hour, from then on.")
	d.SetExtraChild(box)
	d.AddResponse("cancel", "Cancel")
	d.AddResponse("ok", "Wait")
	d.SetResponseAppearance("ok", adw.ResponseSuggested)
	d.SetDefaultResponse("ok")
	d.SetCloseResponse("cancel")
	d.SetResponseEnabled("ok", true)
	d.ConnectResponse(func(r string) {
		defer v.Focus()
		if r != "ok" {
			return
		}
		var at time.Time
		if text := strings.TrimSpace(when.Text()); text != "" {
			t, err := todo.ParseWhen(text, time.Now())
			if err != nil {
				if v.win != nil {
					v.win.say("Not a time", err.Error())
				}
				return
			}
			at = t
		}
		v.list.SetEvent(it.ID, at, what.Text(), ids[after.Selected()], email.Text())
	})
	d.Present(v)
	when.GrabFocus()
}

// priorityChip is a small coloured "P2" for an item's priority; nil for none.
func priorityChip(p int) *gtk.Label {
	if p < 1 || p > 5 {
		return nil
	}
	l := label(fmt.Sprintf("P%d", p), "todo-prio", fmt.Sprintf("todo-p%d", p))
	l.SetTooltipText(fmt.Sprintf("Priority %d of 5 (P1 is the most urgent)", p))
	return l
}

// priorityRow sets an item's priority: P1 to P5, or none (–), the one it has marked.
func (v *todoView) priorityRow(it *todo.Item, done func()) *gtk.Box {
	row := hbox(2, "todo-prio-row")
	now := v.list.Priorities()[it.ID]
	for p := 1; p <= 6; p++ {
		text, set := fmt.Sprintf("P%d", p), p
		if p == 6 {
			text, set = "–", 0
		}
		b := gtk.NewButtonWithLabel(text)
		b.AddCSSClass("flat")
		if set == now {
			b.AddCSSClass("todo-prio-now")
		}
		if set == 0 {
			b.SetTooltipText("No priority")
		} else {
			b.SetTooltipText(fmt.Sprintf("Priority %d of 5 (P1 is the most urgent)", set))
		}
		b.ConnectClicked(func() {
			done()
			v.later(func() { v.list.SetPriority(it.ID, set) })
		})
		row.Append(b)
	}
	return row
}

// showHistory shows what happened to a task, and who did it, the newest first.
func (v *todoView) showHistory(it *todo.Item) {
	title, _ := todo.Split(it.Text)
	h := v.list.History(it.ID)
	box := vbox(6)
	if len(h) == 0 {
		box.Append(wrapped("Nothing yet: the history starts with the next change.", "dim-label"))
	}
	for i := len(h) - 1; i >= 0; i-- {
		c := h[i]
		line := vbox(0)
		head := label(c.At.Format("Mon 2 Jan 15:04")+" · "+v.who(c.Who), "caption", "dim-label")
		head.SetXAlign(0)
		line.Append(head)
		line.Append(wrapped(capital(c.What)))
		box.Append(line)
	}
	scroll := gtk.NewScrolledWindow()
	scroll.SetChild(box)
	scroll.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	scroll.SetMaxContentHeight(420)
	scroll.SetPropagateNaturalHeight(true)
	d := adw.NewAlertDialog("History", title)
	d.SetExtraChild(scroll)
	d.AddResponse("close", "Close")
	d.SetCloseResponse("close")
	d.ConnectResponse(func(string) { v.Focus() })
	d.Present(v)
}

// who names who changed a task, for its history.
func (v *todoView) who(who string) string {
	if id, ok := strings.CutPrefix(who, "session:"); ok {
		for c := range v.app.conversations() {
			if c.S.ID == id {
				return "session “" + c.Label() + "”"
			}
		}
		return "a session"
	}
	switch who {
	case "you":
		return "you"
	case "update":
		return "the list's update"
	case "check":
		return "a check"
	case "app":
		return "the app"
	}
	return who
}

// askEdit changes a task: its title and details, its theme, and who it came from.
func (v *todoView) askEdit(it *todo.Item, theme string) {
	title, details := todo.Split(it.Text)
	o := v.list.Origins()[it.ID]
	rows := gtk.NewListBox()
	rows.AddCSSClass("boxed-list")
	rows.SetSelectionMode(gtk.SelectionNone)
	field := func(name, text string) *adw.EntryRow {
		e := adw.NewEntryRow()
		e.SetTitle(name)
		e.SetText(text)
		e.SetActivatesDefault(true)
		rows.Append(e)
		return e
	}
	titleF := field("Task", title)
	detailsF := field("Details", details)
	// The themes, by their names; the one it is under first chosen.
	names := []string{"No theme"}
	at := 0
	for _, t := range todo.Parse(v.list.Text()) {
		if len(t.Children) == 0 || t.ID == it.ID {
			continue
		}
		name, _ := todo.Split(t.Text)
		name, _, _ = strings.Cut(name, " - ")
		names = append(names, capital(strings.TrimSpace(name)))
		if strings.EqualFold(strings.TrimSpace(name), strings.TrimSpace(theme)) {
			at = len(names) - 1
		}
	}
	prioF := adw.NewComboRow()
	prioF.SetTitle("Priority")
	prioF.SetModel(gtk.NewStringList([]string{"None", "P1 (the most urgent)", "P2", "P3", "P4", "P5"}))
	prioF.SetSelected(uint(v.list.Priorities()[it.ID]))
	themeF := adw.NewComboRow()
	themeF.SetTitle("Theme")
	themeF.SetModel(gtk.NewStringList(names))
	themeF.SetSelected(uint(at))
	rows.Append(themeF)
	rows.Append(prioF)
	whoF := field("From: who asked for it", o.Who)
	viaF := field("Via: Slack, email, a meeting", o.Via)
	linkF := field("Link: the message it came in", o.Link)
	d := adw.NewAlertDialog("Edit Task", "")
	d.SetExtraChild(rows)
	d.AddResponse("cancel", "Cancel")
	d.AddResponse("ok", "Save")
	d.SetResponseAppearance("ok", adw.ResponseSuggested)
	d.SetDefaultResponse("ok")
	d.SetCloseResponse("cancel")
	d.ConnectResponse(func(r string) {
		defer v.Focus()
		if r != "ok" {
			return
		}
		text := strings.TrimSpace(titleF.Text())
		if d := strings.TrimSpace(detailsF.Text()); d != "" {
			text += " | " + d
		}
		to := ""
		if i := themeF.Selected(); i > 0 {
			to = names[i]
		}
		was := theme
		if at == 0 {
			was = ""
		}
		err := v.list.EditItem(it.ID, text, was, to, todo.Origin{Who: whoF.Text(), Via: viaF.Text(), Link: linkF.Text()})
		if err == nil {
			err = v.list.SetPriority(it.ID, int(prioF.Selected()))
		}
		if err != nil && v.win != nil {
			v.win.say("Not saved", err.Error())
		}
	})
	d.Present(v)
	titleF.GrabFocus()
}

// askSub asks for a subtask of a task, and puts it under it.
func (v *todoView) askSub(it *todo.Item) {
	rows := gtk.NewListBox()
	rows.AddCSSClass("boxed-list")
	rows.SetSelectionMode(gtk.SelectionNone)
	field := func(name string) *adw.EntryRow {
		e := adw.NewEntryRow()
		e.SetTitle(name)
		e.SetActivatesDefault(true)
		rows.Append(e)
		return e
	}
	titleF, detailsF := field("Subtask"), field("Details")
	title, _ := todo.Split(it.Text)
	d := adw.NewAlertDialog("Add Subtask", "Under “"+capital(bare(title))+"”")
	d.SetExtraChild(rows)
	d.AddResponse("cancel", "Cancel")
	d.AddResponse("ok", "Add")
	d.SetResponseAppearance("ok", adw.ResponseSuggested)
	d.SetDefaultResponse("ok")
	d.SetCloseResponse("cancel")
	d.ConnectResponse(func(r string) {
		defer v.Focus()
		text := strings.TrimSpace(titleF.Text())
		if r != "ok" || text == "" {
			return
		}
		if d := strings.TrimSpace(detailsF.Text()); d != "" {
			text += " | " + d
		}
		// It shows under its task, unfolded.
		v.list.State.Collapsed = slices.DeleteFunc(v.list.State.Collapsed, func(k string) bool { return k == "^"+it.ID })
		if _, err := v.list.AddUnder(it, text); err != nil && v.win != nil {
			v.win.say("Not added", err.Error())
		}
	})
	d.Present(v)
	titleF.GrabFocus()
}

// eventHappened tells the user that what a task waited for happened.
func (a *App) eventHappened(list *todo.Compiler, e todo.Event) {
	title := "A task can go on"
	for _, theme := range todo.Parse(list.Text()) {
		var find func([]*todo.Item)
		find = func(items []*todo.Item) {
			for _, it := range items {
				if it.ID == e.Item {
					title, _ = todo.Split(it.Text)
				}
				find(it.Children)
			}
		}
		find([]*todo.Item{theme})
	}
	n := gio.NewNotification(title)
	body := "It's time: " + e.Label()
	if !e.ToCheck() && e.At.IsZero() {
		body = "Its turn: " + e.Label()
	}
	if e.ToCheck() {
		body = "Happened: " + e.Label()
		if e.Note != "" {
			body += "\n" + e.Note
		}
	}
	n.SetBody(body)
	n.SetPriority(gio.NotificationPriorityHigh)
	a.SendNotification("todo-event-"+e.Item, n)
}

// taskOfAsk is the ID of the shown task that a check or question is about, "" if none: a
// check of the app's own has the task's ID in its own, one of Claude's names the task.
func (v *todoView) taskOfAsk(items []*todo.Item, id, about string) string {
	if _, rest, ok := strings.Cut(id, ":"); ok && (strings.HasPrefix(id, "resolve:") || strings.HasPrefix(id, "event:")) {
		rest = strings.TrimPrefix(rest, "^") // resolve:^k3f9, event:k3f9
		if findShown(items, func(it *todo.Item) bool { return it.ID == rest }) != nil {
			return rest
		}
	}
	about = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(about), "- "))
	if about == "" {
		return ""
	}
	if _, i, ok := strings.Cut(about, "^"); ok { // its ID
		key := strings.Fields(i + " ")[0]
		if it := findShown(items, func(it *todo.Item) bool { return it.ID != "" && it.ID == key }); it != nil {
			return it.ID
		}
	}
	title, _ := todo.Split(about)
	same := func(it *todo.Item) bool {
		t, _ := todo.Split(it.Text)
		return it.ID != "" && len(it.Children) == 0 && (strings.EqualFold(it.Text, about) || strings.EqualFold(t, title))
	}
	if it := findShown(items, same); it != nil {
		return it.ID
	}
	return ""
}

func findShown(items []*todo.Item, f func(*todo.Item) bool) *todo.Item {
	for _, it := range items {
		if f(it) {
			return it
		}
		if c := findShown(it.Children, f); c != nil {
			return c
		}
	}
	return nil
}
