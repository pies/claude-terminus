package ui

import (
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"

	"claude-terminus/internal/server"
	"claude-terminus/internal/todo"
)

// To-do lists (with New) that the server on this computer keeps (internal/server/lists.go), when it
// runs the sessions. The app has a copy of each, and sends what the user does to it.

// farList is one of them. All of it is for the main loop.
type farList struct {
	link *link
	id   string
	want *server.ListFor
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

func (a *App) newFarList(l *link, id string, want *server.ListFor, cfg *todo.Config) *todo.Compiler {
	f := &farList{link: l, id: id, want: want, all: todo.Parts{}, news: todo.Parts{}, order: make(chan todo.Action, 256)}
	t, err := todo.NewCopy(f.send)
	if err != nil {
		warn("no copy of the to-do list", err)
		return nil
	}
	*t.Config = *cfg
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

// mainList is the ID of the list that the session's Terminus MCP works on, when it runs on another
// computer: its task's, or the window's.
func (c *Conversation) mainList() string {
	if c.computer == nil {
		return ""
	}
	if c.todoList == "" {
		if t := c.taskList(); t != nil {
			c.todoList = t.Target
		} else if c.pane != nil {
			if t := c.pane.win.todoList(); t != nil {
				return server.ListID(t.Target)
			}
		}
	}
	if c.todoList == "" {
		return ""
	}
	return server.ListID(c.todoList)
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
		if t.IsCopy() == there {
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

// troubleText says that the list shown is not what the server has now; "": it is.
func (v *todoView) troubleText() string {
	if f := v.app.farList(v.list); f != nil && f.came && f.problem != "" {
		return "no connection: " + f.problem
	}
	return ""
}

// findThere looks for a task's session on the other computers, and opens it. If none has it, it calls none.
func (w *Window) findThere(id string, place placer, none func()) {
	type found struct {
		on *computer
		e  server.Earlier
		no error
	}
	all := slices.Clone(w.app.computers)
	results := make(chan *found, len(all))
	for _, on := range all {
		go func() {
			r, err := on.call(server.Call{Do: "earlier"})
			if err != nil {
				results <- &found{on: on, no: err}
				return
			}
			if i := slices.IndexFunc(r.Earlier, func(e server.Earlier) bool { return e.ID == id }); i >= 0 {
				results <- &found{on: on, e: r.Earlier[i]}
				return
			}
			results <- nil
		}()
	}
	go func() {
		var missing *found
		for range all {
			f := <-results
			if f != nil && f.no != nil {
				missing = f
			} else if f != nil {
				idle(func() { w.openThere(f.on, id, f.e.Cwd, f.e.Title, "", place) })
				return
			}
		}
		idle(func() {
			if missing != nil {
				w.say("The Task's Session Was Not Found", "It may be on "+missing.on.Name+": "+missing.no.Error()+". “Start a Session for This” starts another one.")
				return
			}
			none()
		})
	}()
}
