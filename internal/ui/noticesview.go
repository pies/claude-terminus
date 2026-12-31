package ui

import (
	"cmp"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	glibv2 "github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"terminus/internal/claude"
	"terminus/internal/project"
	"terminus/internal/server"
	"terminus/internal/todo"
)

// The bell in a window's header: all that the servers say the user should know, also what the
// desktop no longer shows, or showed without saying what it is about.

// toKnow is a notice, and the connection it came by.
type toKnow struct {
	server.Notice
	link *link
}

// toldNow are the notices there are, the newest first. What a computer says itself doesn't count
// again as said by the main server.
func (a *App) toldNow() []toKnow { return a.told(func(l *link) []server.Notice { return l.notices }) }

// toldBefore is the history, with what there is now in it.
func (a *App) toldBefore() []toKnow { return a.told(func(l *link) []server.Notice { return l.past }) }

func (a *App) told(of func(*link) []server.Notice) (out []toKnow) {
	direct := map[string]bool{}
	for _, c := range a.computers {
		if c.link.notices == nil {
			continue
		}
		direct[c.Name] = true
		for _, n := range of(&c.link) {
			if n.Computer == "" {
				n.Computer = c.Name
				out = append(out, toKnow{n, &c.link})
			}
		}
	}
	for _, n := range of(&a.link) {
		if !direct[n.Computer] {
			out = append(out, toKnow{n, &a.link})
		}
	}
	sortTold(out)
	return out
}

func sortTold(all []toKnow) {
	slices.SortStableFunc(all, func(a, b toKnow) int { return cmp.Or(b.At.Compare(a.At), strings.Compare(a.ID, b.ID)) })
}

// getPast reads what the user was told before, from this computer's server and those with a connection
// of their own, and then calls done.
func (a *App) getPast(done func()) {
	links := []*link{&a.link}
	for _, c := range a.computers {
		if c.link.notices != nil {
			links = append(links, &c.link)
		}
	}
	go func() {
		past := map[*link][]server.Notice{}
		for _, l := range links {
			r, err := l.ask(server.Call{Do: "notice-history"})
			if err != nil { // such as an older server: what there is now still shows
				slog.Debug("no history of notifications", "error", err)
				continue
			}
			past[l] = append([]server.Notice{}, r.Told...)
		}
		idle(func() {
			for l, all := range past {
				l.past = all
			}
			done()
		})
	}()
}

// same is whether two are the same thing told, and not the next of its kind.
func (n toKnow) same(o toKnow) bool { return n.link == o.link && n.ID == o.ID && n.At.Equal(o.At) }

// noticesBell is the button, and what it opens: what is new, and what there was before. Closed again,
// nothing is new any more.
type noticesBell struct {
	*gtk.MenuButton
	w      *Window
	count  *gtk.Label
	list   *gtk.ListBox // nil: closed
	runs   []func()
	fresh  []toKnow // those that were new when it opened, or came since
	rows   []noticeRow
	most   int // of them that show
	more   *gtk.Button
	scroll *gtk.ScrolledWindow
}

func (w *Window) newNoticesBell() *noticesBell {
	b := &noticesBell{MenuButton: gtk.NewMenuButton(), w: w, count: label("", "todo-feed-count")}
	in := hbox(4)
	in.Append(gtk.NewImageFromIconName("preferences-system-notifications-symbolic"))
	b.count.SetVAlign(gtk.AlignCenter)
	in.Append(b.count)
	b.SetChild(in)
	b.AddCSSClass("flat")
	b.SetCreatePopupFunc(func(*gtk.MenuButton) { b.SetPopover(b.popover()) })
	b.show(w.app.toldNow())
	return b
}

func (a *App) showBells() {
	all := a.toldNow()
	for _, w := range a.windows {
		if w.bell != nil {
			w.bell.show(all)
		}
	}
}

func (b *noticesBell) show(all []toKnow) {
	b.count.SetText(countText(len(all)))
	b.count.SetVisible(len(all) > 0)
	tip := "Notifications"
	if len(all) > 0 {
		tip = plural(len(all), "new notification")
	}
	b.SetTooltipText(tip)
	if b.list != nil {
		b.refresh()
	}
}

// refresh shows what is there now, and once the servers have said it, the history.
func (b *noticesBell) refresh() {
	b.fill()
	b.w.app.getPast(func() {
		if b.list != nil {
			b.fill()
		}
	})
}

func countText(n int) string {
	if n > 99 {
		return "99+"
	}
	return strconv.Itoa(n)
}

func (b *noticesBell) popover() *gtk.Popover {
	pop, box := gtk.NewPopover(), vbox(0)
	pop.AddCSSClass("notices")
	b.list = gtk.NewListBox()
	b.list.SetSelectionMode(gtk.SelectionNone)
	b.list.AddCSSClass("notices-list")
	b.list.ConnectRowActivated(func(r *gtk.ListBoxRow) {
		if i := r.Index(); i < len(b.runs) && b.runs[i] != nil {
			b.runs[i]()
		}
	})
	scroll := gtk.NewScrolledWindow()
	b.scroll = scroll
	scroll.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	scroll.SetPropagateNaturalHeight(true)
	scroll.SetMaxContentHeight(560)
	b.more = gtk.NewButtonWithLabel("Show More")
	b.more.AddCSSClass("flat")
	b.more.SetFocusOnClick(false) // it can go, and the list would follow the focus to its start
	b.more.ConnectClicked(func() { b.most += noticesPage; b.draw() })
	in := vbox(4)
	in.Append(b.list)
	in.Append(b.more)
	scroll.SetChild(in)
	box.Append(scroll)
	box.SetSizeRequest(400, -1)
	pop.SetChild(box)
	pop.ConnectClosed(func() {
		b.w.app.dismiss(b.fresh)
		b.list, b.more, b.scroll, b.runs, b.rows, b.fresh = nil, nil, nil, nil, nil, nil
		if b.w.IsActive() {
			b.w.refocus()
		}
	})
	b.fresh, b.most = nil, noticesPage
	b.refresh()
	return pop
}

// noticesPage is how many show at first, and how many more each time.
const noticesPage = 40

// noticeRow is a notice in the list, or the title of a part of it.
type noticeRow struct {
	part  string
	n     toKnow
	fresh bool
}

func (r noticeRow) same(o noticeRow) bool {
	return r.part == o.part && r.fresh == o.fresh && r.n.same(o.n) && r.n.Over == o.n.Over
}

func (b *noticesBell) fill() {
	now, past := b.w.app.toldNow(), b.w.app.toldBefore()
	for _, n := range now {
		if !slices.ContainsFunc(b.fresh, n.same) {
			b.fresh = append(b.fresh, n)
		}
	}
	for i, n := range b.fresh { // such as a request that was answered since
		if j := slices.IndexFunc(past, n.same); j >= 0 {
			b.fresh[i].Over = past[j].Over
		}
	}
	sortTold(b.fresh)
	var rows []noticeRow
	part := func(title string, all []toKnow, fresh bool) {
		if len(all) > 0 {
			rows = append(rows, noticeRow{part: title})
		}
		for _, n := range all {
			rows = append(rows, noticeRow{n: n, fresh: fresh})
		}
	}
	part("New", b.fresh, true)
	part("Earlier", slices.DeleteFunc(past, func(n toKnow) bool { return slices.ContainsFunc(b.fresh, n.same) }), false)
	if b.rows != nil && slices.EqualFunc(rows, b.rows, noticeRow.same) {
		return
	}
	b.rows = append([]noticeRow{}, rows...)
	at := b.scroll.VAdjustment().Value()
	b.list.RemoveAll()
	b.runs = nil
	if len(rows) == 0 {
		none := wrapped("No notifications yet. When a session waits for you or has finished, or a task's time has come, it shows here.", "dim-label")
		none.SetMaxWidthChars(44)
		b.list.Append(row(none))
		b.runs = append(b.runs, nil)
	}
	b.draw()
	if at > 0 { // once the rows have their places
		after(50, func() bool {
			if b.list != nil {
				b.scroll.VAdjustment().SetValue(at)
			}
			return false
		})
	}
}

// draw adds the rows that aren't there yet, up to the most.
func (b *noticesBell) draw() {
	for i := len(b.runs); i < min(b.most, len(b.rows)); i++ {
		if r := b.rows[i]; r.part != "" {
			b.list.Append(row(label(r.part, "heading"), "notices-part"))
			b.runs = append(b.runs, nil)
		} else {
			b.add(r.n, r.fresh)
		}
	}
	b.more.SetVisible(len(b.rows) > b.most)
}

func (b *noticesBell) add(n toKnow, fresh bool) {
	a := b.w.app
	texts, top := vbox(2), hbox(8)
	title := label(n.Title, "heading")
	title.SetEllipsize(pango.EllipsizeEnd)
	title.SetHExpand(true)
	title.SetTooltipText(n.Title)
	top.Append(title)
	at := when(n.At.Local())
	if n.Computer != "" {
		at = n.Computer + ", " + at
	}
	top.Append(label(at, "caption", "dim-label"))
	texts.Append(top)
	if n.Body != "" {
		lines := strings.SplitN(n.Body, "\n", 4)
		body := wrapped(strings.Join(lines[:min(3, len(lines))], "\n"))
		body.SetTooltipText(n.Body)
		body.SetLines(3) // of each
		body.SetEllipsize(pango.EllipsizeEnd)
		body.SetMaxWidthChars(44)
		texts.Append(body)
	}
	run, name := a.noticeAction(b.w, n)
	buttons := hbox(6)
	button := func(name string, f func()) {
		o := gtk.NewButtonWithLabel(name)
		o.ConnectClicked(f)
		buttons.Append(o)
	}
	do := func(name, target string) func() {
		return func() { a.ActivateAction(name, glibv2.NewVariantString(target)) }
	}
	here := n.link.way == nil && n.Computer == ""
	switch {
	case n.Over:
	case n.Session != "" && n.Request != "" && here:
		button("Allow", do("allow", n.Session+" "+n.Request+" "+n.Key))
	case n.Session != "" && n.Request != "" && n.link.way != nil:
		button("Allow", func() { go n.link.ask(server.Call{Do: "allow", Key: n.Key, Request: n.Request}) })
	case n.Vault != "" && here:
		button("Renew", do("renew-vault", n.Vault))
	case n.Kind == "foreign" && here:
		button("Allow", do("allow-check", n.Key+" "+n.Request))
	}
	if buttons.FirstChild() != nil {
		buttons.SetMarginTop(4)
		texts.Append(buttons)
	}
	r := gtk.NewListBoxRow()
	r.SetChild(texts)
	r.SetActivatable(run != nil)
	if fresh {
		r.AddCSSClass("notices-new")
	}
	if run != nil {
		r.SetTooltipText(name)
		r.SetCursor(gdk.NewCursorFromName("pointer", nil))
	}
	b.list.Append(r)
	if run == nil {
		b.runs = append(b.runs, nil)
		return
	}
	b.runs = append(b.runs, func() { b.Popdown(); run() })
}

// canDismiss: a computer that wants to join has to be answered.
func canDismiss(n toKnow) bool { return n.Kind != "join" }

// noticeAction is what a click on a notice does, and its name; nil: nothing.
func (a *App) noticeAction(w *Window, n toKnow) (func(), string) {
	switch {
	case n.Session != "":
		return func() { a.openTold(w, n) }, "Open the session"
	case n.Task != "":
		return func() { a.showTask(n.List, n.Task) }, "Show the task in To Do"
	case n.link.way != nil || n.Computer != "": // to be seen to there
		return nil, ""
	case n.Kind == "join":
		return func() { a.askJoin(n.Request, "") }, "Type its code"
	case n.Kind == "foreign":
		return func() { a.showTask(n.Key, n.Request) }, "Show the task in To Do"
	case n.Kind == "differ":
		return a.showServerPreferences, "Open Preferences > Server"
	}
	return nil, ""
}

func (a *App) showServerPreferences() {
	if d, _ := a.preferences(); d != nil {
		d.SetVisiblePageName("Server")
	}
}

// openTold opens the session of a notice, also one without a tab.
func (a *App) openTold(w *Window, n toKnow) {
	if a.GoTo(n.Session) {
		return
	}
	var on *computer
	from := n.link
	if n.Computer != "" {
		i := slices.IndexFunc(a.computers, func(c *computer) bool { return c.Name == n.Computer })
		if i < 0 {
			w.toast("That session is on " + n.Computer + ", which is not paired with this computer")
			return
		}
		on = a.computers[i]
		from = &on.link
	}
	var st *server.State
	if over := from.over.Load(); over != nil {
		if i := slices.IndexFunc(over.Sessions, func(s *server.State) bool { return s.ID == n.Session }); i >= 0 {
			st = over.Sessions[i]
		}
	}
	switch {
	case st == nil && on == nil: // it was closed since
		info, err := claude.ReadInfo(claude.FindTranscript(n.Session))
		if err != nil {
			w.toast("That session is no longer there")
			return
		}
		w = w.windowOf(info.ID, info.Cwd)
		w.OpenSession(info, w.Account(), "")
		a.GoTo(info.ID)
	case st == nil:
		w.toast("That session is closed. Open a Session (Ctrl+O) finds it")
	case on != nil:
		w.openThere(on, st.ID, st.Cwd, st.Title, st.Account, w.inTab)
	default:
		w.windowOf(st.ID, st.Cwd).OpenSession(&claude.SessionInfo{ID: st.ID, Cwd: st.Cwd, Title: st.Title}, st.Account, "")
		a.GoTo(st.ID)
	}
}

func (w *Window) toast(text string) { w.toasts.AddToast(adw.NewToast(text)) }

// dismiss says that the user has seen these: they go on all of their devices.
func (a *App) dismiss(all []toKnow) {
	go func() {
		for _, n := range all {
			if !canDismiss(n) {
				continue
			}
			if _, err := n.link.ask(server.Call{Do: "notice-seen", Text: n.ID}); err != nil {
				slog.Warn("a notification was not taken away", "error", err)
			}
		}
	}()
}

// ShowTask is showTask for a list and a task as one word: list/task.
func (a *App) ShowTask(which string) {
	list, task, _ := strings.Cut(which, "/")
	a.showTask(list, task)
}

// showTask shows a task that the user was told of, in To Do, also of a closed project. They know then.
func (a *App) showTask(list, task string) {
	go a.link.ask(server.Call{Do: "notice-seen", Text: "event/" + list + "/" + task})
	f := a.listByID(list)
	if f == nil || a.listWindow(f.t) == nil {
		for _, st := range a.closed {
			if ownList(st.Project) == list {
				a.openProject(st.Project.Name)
				break
			}
		}
		f = a.listByID(list)
	}
	w := a.active()
	if f == nil || a.listWindow(f.t) == nil {
		if w != nil {
			w.Present()
			w.toast("No open project has the to-do list of that task")
		}
		return
	}
	if w == nil || w.todoList() != f.t {
		w = a.listWindow(f.t)
	}
	w.Present()
	w.revealTask(f.t, task)
	if f.came {
		return
	}
	tries := 0
	after(200, func() bool { // it is on its way
		if tries++; f.came && !w.closing {
			w.revealTask(f.t, task)
		}
		return !f.came && !w.closing && tries < 100
	})
}

func (a *App) listByID(id string) *farList {
	for _, f := range a.lists {
		if f.id == id {
			return f
		}
	}
	return nil
}

// ownList is the ID of a project's own to-do list; "": it has none.
func ownList(p *project.Project) string {
	if p == nil || p.Todo == "" {
		return ""
	}
	_, target := todo.Files(p.Todo)
	return server.ListID(target)
}

// oldID is the app's name for the desktop until 2.0.
const oldID = "local.pies.ClaudeTerminus"

// clearLeftovers takes away the notifications that GNOME kept from an earlier run of the app and that
// no longer hold: it counts them on the app's icon, and nothing else would take them away.
func (a *App) clearLeftovers(now []server.Notice) {
	data, err := os.ReadFile(filepath.Join(claude.DataHome(), "gnome-shell", "notifications"))
	if err != nil {
		return
	}
	kept := savedNotifications(data)
	for _, name := range kept[a.ApplicationID()] {
		if !slices.ContainsFunc(now, func(n server.Notice) bool { return n.ID == name || n.Session == name }) {
			slog.Info("a notification of an earlier run was taken away", "name", name)
			a.WithdrawNotification(name)
		}
	}
	bus := a.DBusConnection()
	if bus == nil {
		return
	}
	for _, name := range kept[oldID] {
		bus.Call(context.Background(), "org.gtk.Notifications", "/org/gtk/Notifications", "org.gtk.Notifications", "RemoveNotification",
			glibv2.NewVariantTuple([]*glibv2.Variant{glibv2.NewVariantString(oldID), glibv2.NewVariantString(name)}), nil, gio.DBusCallFlagsNone, 5000, nil)
	}
}

// savedNotifications reads the file where GNOME keeps the notifications: their names, by app.
func savedNotifications(data []byte) map[string][]string {
	if len(data) == 0 {
		return nil
	}
	out := map[string][]string{}
	all := glibv2.NewVariantFromBytes(glibv2.NewVariantType("a(sa(sv))"), glibv2.NewBytesWithGo(data), false)
	for i := range all.NChildren() {
		app := all.ChildValue(i)
		id, list := app.ChildValue(0).String(), app.ChildValue(1)
		for j := range list.NChildren() {
			out[id] = append(out[id], list.ChildValue(j).ChildValue(0).String())
		}
	}
	return out
}
