package ui

import (
	"cmp"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"claude-terminus/internal/server"
	"claude-terminus/internal/todo"
)

// To-do lists (with New) that a server keeps (internal/server/lists.go): this computer's, when it
// runs the sessions, or another's. The app has a copy of each, and sends what the user does to it.

// farList is one of them. All of it is for the main loop.
type farList struct {
	link *link
	on   *computer // nil: this one
	id   string
	want *server.ListFor // from this computer's server, which may not have it yet
	t    *todo.Compiler

	all, news todo.Parts // what the server said, and what of it the copy doesn't have yet
	came      bool
	problem   string // it can't be had
	gone      bool
	sent      int // actions on their way: what comes meanwhile waits for them
	order     chan todo.Action
}

// serverLists is whether this computer's server keeps lists: not one from before that, which still
// runs. Before the first connection, it is taken to.
func (l *link) serverLists() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.client == nil || l.client.Lists
}

// farList is the one that a copy is of; nil: the app keeps the list itself.
func (a *App) farList(t *todo.Compiler) *farList {
	for _, f := range a.lists {
		if f.t == t {
			return f
		}
	}
	return nil
}

// listComputer is where a list is kept; nil: here.
func (a *App) listComputer(t *todo.Compiler) *computer {
	if f := a.farList(t); f != nil {
		return f.on
	}
	return nil
}

func (a *App) newFarList(l *link, on *computer, id string, want *server.ListFor, cfg *todo.Config) *todo.Compiler {
	f := &farList{link: l, on: on, id: id, want: want, all: todo.Parts{}, news: todo.Parts{}, order: make(chan todo.Action, 256)}
	t, err := todo.NewCopy(f.send)
	if err != nil {
		warn("no copy of the to-do list", err)
		return nil
	}
	if cfg != nil {
		*t.Config = *cfg
	}
	t.Changed = func() { a.listChanged(t) }
	f.t = t
	a.lists = append(a.lists, f)
	l.lists.Store(id, f)
	go func() {
		for act := range f.order {
			_, err := l.ask(server.Call{Do: "list-do", Key: id, Action: &act})
			idle(func() { f.done(err) })
		}
	}()
	f.open()
	return t
}

// listKey names a list among todos: Claude's file, or for another computer's what listThere takes.
func (a *App) listKey(t *todo.Compiler) string {
	if t == nil {
		return ""
	}
	if f := a.farList(t); f != nil && f.on != nil {
		return f.on.id() + "/" + f.id
	}
	return t.Target
}

// listThere is the ID of the list whose task the session works on, on another computer: that one
// gives it the list's tools.
func (c *Conversation) listThere() string {
	if c.computer == nil {
		return ""
	}
	if c.todoList == "" {
		c.todoList = theApp.listKey(c.taskList())
	}
	_, id, _ := strings.Cut(c.todoList, "/")
	return id
}

// listThere is another computer's list: key is that computer's ID and the list's.
func (a *App) listThere(key string) *todo.Compiler {
	c, id, _ := strings.Cut(key, "/")
	on := a.computer(c)
	if on == nil || !keepRunning {
		return nil
	}
	if t := a.todos[key]; t != nil {
		return t
	}
	t := a.newFarList(&on.link, on, id, nil, nil)
	if t != nil {
		a.todos[key] = t
	}
	return t
}

// open has the server send the list, all of it first.
func (f *farList) open() {
	go func() {
		_, err := f.link.ask(server.Call{Do: "list", Key: f.id, For: f.want})
		idle(func() {
			if err != nil {
				slog.Warn("no to-do list from the server", "error", err)
				f.trouble(err.Error())
			} else {
				f.trouble("")
			}
			if err != nil {
				f.link.listsAgain()
			}
		})
	}()
}

// trouble says why the list can't be had; "": it can.
func (f *farList) trouble(why string) {
	if f.problem != why && !f.gone {
		f.problem = why
		f.t.Changed()
	}
}

// listsAgain connects again, for the lists, a little later. (Tabs have ways of their own.)
func (l *link) listsAgain() {
	if !l.listing.CompareAndSwap(false, true) {
		return
	}
	go func() {
		time.Sleep(restAfter + time.Second)
		l.listing.Store(false)
		l.mu.Lock()
		gone, connected := l.gone, l.client != nil
		l.mu.Unlock()
		switch {
		case gone:
		case connected:
			l.openLists()
		default:
			if _, err := l.to(); err != nil { // else arrived opens them
				l.lists.Range(func(_, v any) bool {
					idle(func() { v.(*farList).trouble(err.Error()) })
					return true
				})
				l.listsAgain()
			}
		}
	}()
}

// openLists is for a new connection.
func (l *link) openLists() {
	l.lists.Range(func(_, v any) bool {
		idle(v.(*farList).open)
		return true
	})
}

func (l *link) hasLists() (any bool) {
	l.lists.Range(func(_, _ interface{}) bool { any = true; return false })
	return any
}

func (f *farList) send(a todo.Action) {
	if f.gone {
		return
	}
	f.sent++
	f.order <- a
}

func (f *farList) done(err error) {
	f.sent--
	if err != nil {
		slog.Warn("the to-do list was not changed", "error", err)
		for _, v := range theApp.todoViews() {
			if v.list == f.t && v.win != nil {
				v.win.toasts.AddToast(adw.NewToast("The to-do list was not changed: " + err.Error()))
				break
			}
		}
	}
	f.take()
}

// listNews takes in what the server says of a list.
func (l *link) listNews(n *server.ListNews) {
	v, ok := l.lists.Load(n.ID)
	if !ok {
		return
	}
	f := v.(*farList)
	if n.Event != nil {
		theApp.eventHappened(f.t, *n.Event)
	}
	if len(n.Parts) > 0 {
		maps.Copy(f.all, n.Parts)
		maps.Copy(f.news, n.Parts)
		f.take()
	}
}

func (f *farList) take() {
	if f.gone || f.sent > 0 || len(f.all) == 0 {
		return
	}
	before := map[string]string{}
	for _, k := range f.t.State.Checks {
		before[k.Session] = k.State
	}
	first := !f.came
	f.came = true
	news := f.news
	f.news = todo.Parts{}
	f.t.Take(f.all, news)
	if first { // its header is as the list says
		for _, w := range theApp.windows {
			if w.todo != nil && w.todo.list == f.t {
				w.setTodo(w.newTodoView())
			}
		}
		return
	}
	if slices.ContainsFunc(f.t.State.Checks, func(k todo.Check) bool {
		return k.State != "running" && before[k.Session] != k.State
	}) {
		theApp.markTodo(f.t)
	}
}

// listsMoved is for a new connection to this computer's server: the lists go to it, or, if it is one
// from before it kept any, stay in the app.
func (a *App) listsMoved() {
	there := keepRunning && a.link.serverLists()
	var old []*todo.Compiler
	for key, t := range a.todos {
		if a.listComputer(t) != nil || t.IsCopy() == there {
			continue
		}
		if !t.IsCopy() && t.Busy() { // once its update is done
			after(5000, func() bool { a.listsMoved(); return false })
			continue
		}
		old = append(old, t)
		delete(a.todos, key)
	}
	if len(old) == 0 {
		return
	}
	for _, w := range a.windows {
		w.refreshTodo()
	}
	for _, t := range old {
		if f := a.farList(t); f != nil {
			a.dropList(f)
		}
		t.Retire()
	}
}

func (a *App) dropList(f *farList) {
	f.link.lists.CompareAndDelete(f.id, f)
	close(f.order)
	f.gone = true
	a.lists = slices.DeleteFunc(a.lists, func(o *farList) bool { return o == f })
}

// dropLists is for a computer that is no longer one of the user's. The windows show this one's.
func (a *App) dropLists(c *computer) {
	for _, f := range slices.Clone(a.lists) {
		if f.on != c {
			continue
		}
		delete(a.todos, c.id()+"/"+f.id)
		for _, w := range a.windows {
			if strings.HasPrefix(w.todoOn, c.id()+"/") {
				w.showListOf("")
			}
		}
		a.dropList(f)
		f.t.Retire()
	}
}

// waitText is what the view shows in place of a list that isn't there yet.
func (v *todoView) waitText() string {
	f := v.app.farList(v.list)
	switch {
	case f == nil || f.came:
		return ""
	case f.problem != "":
		return f.problem + "."
	}
	return "Getting the list…"
}

// placeText says where the list is, for its status: "" for here.
func (v *todoView) placeText() string {
	f := v.app.farList(v.list)
	if f == nil || f.on == nil {
		return ""
	}
	if f.problem != "" {
		return "no connection to " + f.on.Name
	}
	return "on " + f.on.Name
}

// listRows are for choosing the list that the window shows, if other computers have some.
func (v *todoView) listRows(pop *gtk.Popover, box *gtk.Box) {
	a, w := v.app, v.win
	if !keepRunning || w == nil {
		return
	}
	open := true
	pop.ConnectClosed(func() { open = false })
	row := func(text, key string) {
		if w.todoOn == key {
			text = "✓ " + text
		}
		menuRow(pop, box, text, func() { w.showListOf(key) })
	}
	headed := false
	head := func() {
		if !headed {
			headed = true
			box.Append(separator())
			box.Append(label("The list of", "dim-label", "caption-heading", "menu-heading"))
			row("This Computer", "")
		}
	}
	if w.todoOn != "" { // the way back, also without a connection
		head()
	}
	a.readComputers(false, func(error) {
		for _, c := range a.computers {
			go func() {
				r, err := c.call(server.Call{Do: "lists"})
				idle(func() {
					if !open || err != nil {
						return
					}
					for _, l := range r.Lists {
						name := c.Name
						if l.Project != "" {
							name += " · " + l.Project
						}
						head()
						row(name, c.id()+"/"+l.ID)
					}
				})
			}()
		}
	})
}

// showListOf shows another computer's list in the window; "" the one of here.
func (w *Window) showListOf(key string) {
	w.todoOn = key
	w.refreshTodo()
	w.app.Save()
}

// workThere opens the session of another computer's task there, or starts one.
func (w *Window) workThere(on *computer, from *todoView, it *todo.Item, text string, fresh bool) {
	list, id := from.list, from.list.SessionOf(it.ID)
	if fresh {
		id = ""
	}
	if c := w.app.session(id); id != "" && c != nil {
		w.app.focus(c)
		return
	}
	go func() {
		about, err := on.itself()
		cwd, title := "", ""
		if err == nil && id != "" { // where was it?
			var r *server.Reply
			if r, err = on.call(server.Call{Do: "earlier"}); err == nil {
				if i := slices.IndexFunc(r.Earlier, func(e server.Earlier) bool { return e.ID == id }); i >= 0 {
					cwd, title = r.Earlier[i].Cwd, r.Earlier[i].Title
				}
			}
		}
		idle(func() {
			switch {
			case err != nil:
				w.say("The Session Was Not Opened", err.Error())
				return
			case cwd != "":
				w.openThere(on, id, cwd, title, "", workPlace(from, w))
				return
			}
			c := NewConversation(newID(), cmp.Or(list.Folder, about.Home), "", "", false)
			c.elsewhere(on)
			c.todoList = w.app.listKey(list)
			list.LinkSession(it.ID, c.S.ID)
			c.first = text
			c.entry.set(text, true)
			workPlace(from, w)(c)
		})
	}()
}

// showCheckThere opens the session of a check that ran on another computer.
func (w *Window) showCheckThere(on *computer, list *todo.Compiler, k todo.Check) {
	go func() {
		about, err := on.itself()
		idle(func() {
			if err != nil {
				w.say("The Session Was Not Opened", err.Error())
				return
			}
			w.openThere(on, k.Session, cmp.Or(list.Folder, about.Home), k.About, "", w.inTab)
		})
	}()
}
