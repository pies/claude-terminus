package ui

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	glibv2 "github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/graphene"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"claude-terminus/internal/claude"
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
	add               *gtk.MenuButton // it opens the field to add a task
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
	searchSw          *searchSwitch                     // the search field, or narrow, its button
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
		status: label("", "todo-quiet"), errorText: wrapped("", "error"), spinner: adw.NewSpinner(),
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
	// The search: a field in the header, in the room that is left; narrow, a button.
	v.searchSw = newSearchSwitch(v.search, "Search (Ctrl+F)", 260, nil)
	v.search.SetTooltipText("Search (Ctrl+F); Esc ends it")
	v.search.ConnectSearchChanged(func() { v.scroll.VAdjustment().SetValue(0); v.render() })
	v.search.ConnectStopSearch(func() { v.search.SetText(""); v.searchSw.btn.Popdown(); v.Focus() })
	addPop.SetHAlign(gtk.AlignStart)     // it is near the left edge: it opens to the right
	v.add.AddCSSClass("todo-add-button") // a button like the sort and Open | All
	v.add.SetVAlign(gtk.AlignCenter)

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
			if hide := !done.Active(); hide != v.list.State.HideDone {
				v.list.State.HideDone = hide
				idle(v.list.SaveView)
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
	for _, w := range []gtk.Widgetter{v.themesBtn, v.add, v.sortHere, v.searchSw.box, more} {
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
	v.bar = bar // in the To Do tool window's header
	bar.SetHExpand(true)
	// What is new in the sources: the New tool window shows it.
	v.feed = v.newFeed()
	bin := adw.NewBreakpointBin() // for how wide it is: the search's form
	bin.SetSizeRequest(200, 120)
	bin.SetVExpand(true)
	bin.SetChild(over)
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
	bin.AddBreakpoint(v.searchSw.breakpoint(searchField))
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

func (v *todoView) startSearch()    { v.searchSw.start() }
func (v *todoView) searching() bool { return strings.TrimSpace(v.search.Text()) != "" }
func (v *todoView) terms() []string { return strings.Fields(strings.ToLower(v.search.Text())) }

// headParts are what of the header the user may hide.
func (v *todoView) headParts() []toolPart {
	return []toolPart{{"themes", "Themes", v.themesBtn}, {"add", "Add", v.add}, {"sort", "Sort", v.sortHere},
		{"search", "Search", v.searchSw.box}, {"options", "Options", v.more}}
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
	v.subs = subCounts(items) // before the filters: all the subtasks count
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
// subCounts are, for each task with subtasks (not a theme), how many are done, of how many.
func subCounts(items []*todo.Item) map[string][2]int {
	out := map[string][2]int{}
	var walk func([]*todo.Item)
	walk = func(items []*todo.Item) {
		for _, it := range items {
			if it.Depth > 0 && len(it.Children) > 0 {
				out[it.ID] = [2]int{len(it.Children) - it.Open(), len(it.Children)}
			}
			walk(it.Children)
		}
	}
	walk(items)
	return out
}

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
