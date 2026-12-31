package server

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"terminus/internal/claude"
	"terminus/internal/project"
	"terminus/internal/service"
	"terminus/internal/todo"
)

// To-do lists (with Inbox, their feed). The server keeps them up to date, with the app open or not:
// it runs the updates, the feed, and the sessions that check tasks (listchecks.go). A client has a
// copy (todo.NewCopy), which gets the parts that change; what the user does there comes as actions.
//
// Which lists: those that the app here has asked for, as long as their projects are open. Another
// device can use these, but name no files. Without the app, it is the one in todo.json. A computer
// that was added to a main server has none (mainlist.go).

// ListFor is a list as the app asks for it: a project's own, or else the app's.
type ListFor struct {
	Project string `json:"project,omitempty"`
	Folder  string `json:"folder,omitempty"`
	File    string `json:"file,omitempty"` // the project's to-do file; "": it uses the app's list
	Account string `json:"account,omitempty"`
}

func (f ListFor) config() *todo.Config {
	c := todo.LoadConfig()
	if f.File != "" {
		if own := c.ForProject(f.Project, f.Folder, f.File); own.Target != c.Target {
			return own
		}
	}
	return c
}

// ListInfo is a list that can be used.
type ListInfo struct {
	ID      string `json:"id"`
	Project string `json:"project,omitempty"` // "": the app's list
	Open    int    `json:"open"`              // tasks
}

// ListNews is what changed in a list, or something its user has to know.
type ListNews struct {
	ID    string     `json:"id"`
	Parts todo.Parts `json:"parts,omitempty"`
}

// ListPage is a list ready to be shown (todo.Page), all of it at each change.
type ListPage struct {
	ID   string     `json:"id"`
	Page *todo.Page `json:"page"`
}

// ListWork is for a session that is to work on a task: what it is told, and where it works. If one
// did already and is on this computer, it is that one's.
type ListWork struct {
	Text    string `json:"text"`
	Cwd     string `json:"cwd"`
	Session string `json:"session,omitempty"`
	Title   string `json:"title,omitempty"`
}

const (
	lookEvery  = 30 * time.Second
	listUnused = 10 * time.Minute // then a list goes whose project was closed
)

type lists struct {
	s    *Server
	file string
	mu   sync.Mutex
	all  map[string]*list
}

// list is one of them. t and what follows it are for its own goroutine (run).
type list struct {
	id   string
	of   *lists
	do   chan func()
	over chan struct{}

	t         *todo.Compiler
	asked     ListFor
	watchers  map[*listWatcher]bool
	changed   bool
	version   int
	unwatched time.Time
	foreign   map[string]bool // notices about tasks that another computer wrote
}

// listWatcher is a client that has a copy.
type listWatcher struct {
	l    *list
	k    *conn
	news chan struct{}
	stop chan struct{}
	page bool       // it gets the page, not the parts
	mu   sync.Mutex // one push at a time: the parts have to come in order
	has  map[string][32]byte
}

// ListID names the list whose Claude's file is target.
func ListID(target string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(target)))[:12] }

func appState(v any) (there bool) {
	return claude.ReadJSON(filepath.Join(claude.StateHome(), "terminus", "state.json"), v)
}

// startLists is for a server that runs as a program: it goes on with the lists it had.
func (s *Server) startLists() {
	ls := &lists{s: s, file: filepath.Join(claude.StateHome(), "terminus", "lists.json"), all: map[string]*list{}}
	s.lists = ls
	if s.main.name() != "" {
		return
	}
	var saved []ListFor
	claude.ReadJSON(ls.file, &saved)
	if !appState(&struct{}{}) {
		saved = []ListFor{{}}
	}
	for _, f := range saved {
		if c := f.config(); c.Target != "" && s.wanted(f, c.Target) {
			if _, err := ls.open(f); err != nil {
				slog.Warn("a to-do list was not opened", "error", err)
			}
		}
	}
}

// wanted: the list is still one of the app's, or of an open project's.
func (s *Server) wanted(f ListFor, target string) bool {
	if f.File == "" {
		return todo.LoadConfig().Target == target
	}
	open, _ := s.projects()
	for _, p := range open {
		if p.Todo != "" {
			if _, t := todo.Files(p.Todo); t == target {
				return true
			}
		}
	}
	return false
}

// projects are those that are open in the app, and the closed ones. Before an app has said which
// there are (spaces.go), they are as it saved them.
func (s *Server) projects() (open, closed []*project.Project) {
	if open, closed, known := s.spaces.projects(); known {
		return open, closed
	}
	type window struct {
		Project *project.Project `json:"project"`
	}
	var st struct {
		Windows []window `json:"windows"`
		Closed  []window `json:"closed"`
	}
	appState(&st)
	for i, w := range append(st.Windows, st.Closed...) {
		switch {
		case w.Project == nil:
		case i < len(st.Windows):
			open = append(open, w.Project)
		default:
			closed = append(closed, w.Project)
		}
	}
	return open, closed
}

func (ls *lists) find(id string) *list {
	if ls == nil {
		return nil
	}
	ls.mu.Lock()
	defer ls.mu.Unlock()
	return ls.all[id]
}

func (ls *lists) each() (out []*list) {
	if ls == nil {
		return nil
	}
	ls.mu.Lock()
	defer ls.mu.Unlock()
	for _, l := range ls.all {
		out = append(out, l)
	}
	slices.SortFunc(out, func(a, b *list) int {
		return cmp.Or(strings.Compare(a.asked.Project, b.asked.Project), strings.Compare(a.id, b.id))
	})
	return out
}

// open gives the list, as the app asks for it.
func (ls *lists) open(f ListFor) (*list, error) {
	if name := ls.s.main.name(); name != "" {
		return nil, fmt.Errorf("The to-do list is on %s, the main server", name)
	}
	c := f.config()
	if c.Target == "" {
		return nil, errors.New("There is no to-do list yet")
	}
	if c.Project == "" {
		f.Project, f.Folder, f.File = "", "", ""
	}
	id := ListID(c.Target)
	ls.mu.Lock()
	defer ls.mu.Unlock()
	l := ls.all[id]
	if l == nil {
		l = &list{id: id, of: ls, do: make(chan func(), 256), over: make(chan struct{}), t: todo.NewCompiler(c), asked: f,
			watchers: map[*listWatcher]bool{}, version: -1, changed: true, unwatched: time.Now()}
		l.set()
		ls.all[id] = l
		go l.run()
		ls.save()
	} else {
		l.post(func() { // the project or the user's notes can be others now
			if l.t.Project != c.Project || l.t.Folder != c.Folder || l.t.Source != c.Source {
				l.t.Project, l.t.Folder, l.t.Source = c.Project, c.Folder, c.Source
				l.changed = true
			}
		})
		if l.asked != f {
			l.asked = f
			ls.save()
		}
	}
	return l, nil
}

// save is called with mu held.
func (ls *lists) save() {
	out := []ListFor{}
	for _, l := range ls.all {
		out = append(out, l.asked)
	}
	if err := writeJSON(ls.file, out); err != nil {
		slog.Warn("the to-do lists' names were not saved", "error", err)
	}
}

func (l *list) wish() ListFor {
	l.of.mu.Lock()
	defer l.of.mu.Unlock()
	return l.asked
}

func (ls *lists) drop(l *list) {
	ls.mu.Lock()
	defer ls.mu.Unlock()
	if ls.all[l.id] == l {
		delete(ls.all, l.id)
		close(l.over)
		ls.save()
	}
}

// close is for the end of the server: the lists are to go on with the next one.
func (ls *lists) close() {
	if ls == nil {
		return
	}
	ls.mu.Lock()
	defer ls.mu.Unlock()
	for id, l := range ls.all {
		delete(ls.all, id)
		close(l.over)
	}
}

// turnEnded: a session has finished a turn. If it works on a task, that may move on.
func (ls *lists) turnEnded(session string) {
	for _, l := range ls.each() {
		l.post(func() { l.t.TaskSessionIdle(session) })
	}
}

// --- one list -------------------------------------------------------------------------------

// set connects the list to the server.
func (l *list) set() {
	t := l.t
	t.Post = l.post
	t.After = func(d time.Duration, f func()) { time.AfterFunc(d, func() { l.post(f) }) }
	t.Changed = func() { l.changed = true }
	t.Account = func() string { return l.wish().Account }
	t.Scope = l.scope
	t.OnEvent = l.happened
	t.Run, t.Allow, t.End = l.startCheck, l.allowCheck, l.endCheck
	if t.PausedBy != "" {
		t.Other = func() bool { return onBus(t.PausedBy) && t.ShownThere() }
	}
}

// post has f run in the list's goroutine. Not from that one itself.
func (l *list) post(f func()) {
	select {
	case l.do <- f:
	case <-l.over:
	}
}

// ask is post and waits for it. false: the list is gone.
func (l *list) ask(f func()) bool {
	done := make(chan struct{})
	l.post(func() { f(); close(done) })
	select {
	case <-done:
		return true
	case <-l.over:
		return false
	}
}

func (l *list) run() {
	second := time.NewTicker(time.Second)
	defer second.Stop()
	for n := 0; ; {
		select {
		case <-l.over:
			l.t.Retire()
			return
		case f := <-l.do:
			f()
		case <-second.C:
			if n++; len(l.watchers) == 0 && n%10 != 3 {
				continue
			}
			if v := l.t.Version(); v != l.version { // a session or a command can change it too
				l.version, l.changed = v, true
				if l.t.StampNew() {
					l.t.SaveView()
				}
			}
			if n%int(lookEvery/time.Second) == 3 {
				l.look()
			}
		}
		if l.changed {
			l.changed = false
			l.settle()
			for w := range l.watchers {
				w.wake()
			}
		}
	}
}

// look does what is due: updates, checks, and what a time has come for.
func (l *list) look() {
	if len(l.watchers) == 0 && time.Since(l.unwatched) > listUnused && !l.of.s.wanted(l.wish(), l.t.Target) {
		go l.of.drop(l)
		return
	}
	now := time.Now()
	l.t.Look()
	for _, e := range l.t.DueEvents(now) {
		l.happened(e)
	}
	if l.of.s.leaving.Load() {
		return // a check would hold up the restart: the new version does it
	}
	l.askForeign(now)
	if q, ok := l.t.NextResolve(now); ok {
		l.startCheck(q) // a task that may be done
	}
	if q, ok := l.t.NextEventCheck(now); ok {
		l.startCheck(q)
	}
}

// askForeign asks the user about the checks of tasks that another computer wrote: Claude would act on
// that text here, with the logins of this computer.
func (l *list) askForeign(now time.Time) {
	asks := map[string]bool{}
	for _, f := range l.t.ForeignChecks(now) {
		id := "foreign/" + l.id + "/" + f.Item
		asks[id] = true
		body := f.Computer + "wrote this task. A session would check it here, with this computer's logins"
		if f.What != "" {
			body += ": has it happened: " + f.What
		}
		l.of.s.notices.set(id, &Notice{Kind: "foreign", Title: "Check “" + f.Title + "”?", Body: body + ".", Key: l.id, Request: f.Item})
	}
	for id := range l.foreign {
		if !asks[id] {
			l.of.s.notices.set(id, nil)
		}
	}
	l.foreign = asks
}

// allowForeign: Claude may check this task, as it is now.
func (ls *lists) allowForeign(list, item string) error {
	if ls == nil {
		return errors.New("There is no list here")
	}
	l := ls.find(list)
	if l == nil {
		return errors.New("The list is not open")
	}
	l.ask(func() {
		l.t.AllowForeign(item)
		l.askForeign(time.Now())
	})
	return nil
}

// happened tells the user.
func (l *list) happened(e todo.Event) {
	id := "event/" + l.id + "/" + e.Item
	n := eventNotice(l.t.Text(), e)
	n.List = l.id
	l.of.s.notices.set(id, nil) // also the same once more is news
	l.of.s.notices.set(id, n)
}

// settle takes away what the user was told of tasks that are done or gone by now.
func (l *list) settle() {
	text := l.t.Text()
	if text == "" { // it may not be read yet
		return
	}
	open := map[string]bool{}
	var walk func([]*todo.Item)
	walk = func(items []*todo.Item) {
		for _, it := range items {
			if !it.Done {
				open[it.ID] = true
			}
			walk(it.Children)
		}
	}
	walk(todo.Parse(text))
	l.of.s.notices.settle(l.id, func(task string) bool { return open[task] })
}

// scope are the sessions that count for the list.
func (l *list) scope() todo.Scope {
	open, closed := l.of.s.projects()
	s := todo.Scope{Yes: map[string]bool{}, No: map[string]bool{}, Open: map[string]bool{}}
	for _, p := range append(open, closed...) {
		c := ListFor{Project: p.Name, Folder: p.Folder, File: p.Todo}.config()
		mine := c.Target == l.t.Target && (c.Project != "" || c.IsWork(p.Folder))
		for _, id := range p.Sessions {
			if mine {
				s.Yes[id] = true
			} else {
				s.No[id] = true
			}
		}
	}
	for _, h := range l.of.s.states() {
		s.Open[h.ID] = true
	}
	for _, k := range l.t.State.Checks {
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

// mcp is the Terminus MCP for a session of the list.
func (l *list) mcp(session string) string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return todo.MCPConfig(exe, l.target(), l.wish().Project, session)
}

func (l *list) target() string { return l.wish().config().Target }

// onBus says whether an app with this name on D-Bus runs. (busctl is systemd's; without it, none does.)
func onBus(name string) bool {
	cmd := exec.Command("busctl", "--user", "call", "org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus", "NameHasOwner", "s", name)
	cmd.Env = append(os.Environ(), service.Environment()...)
	stop := time.AfterFunc(2*time.Second, func() {
		if cmd.Process != nil {
			cmd.Process.Kill()
		}
	})
	defer stop.Stop()
	out, err := cmd.Output()
	return err == nil && strings.TrimSpace(string(out)) == "b true"
}

// --- the clients ----------------------------------------------------------------------------

func (w *listWatcher) wake() {
	select {
	case w.news <- struct{}{}:
	default:
	}
}

// push sends what changed since the last time.
func (w *listWatcher) push() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.page {
		return w.pushPage()
	}
	news := ListNews{ID: w.l.id}
	var err error
	if !w.l.ask(func() {
		var parts todo.Parts
		if parts, err = w.l.t.Parts(); err != nil {
			return
		}
		for name, data := range parts {
			if sum := sha256.Sum256(data); sum != w.has[name] {
				if news.Parts == nil {
					news.Parts = todo.Parts{}
				}
				w.has[name], news.Parts[name] = sum, bytes.Clone(data)
			}
		}
	}) {
		return errors.New("The list is no longer kept here")
	}
	if err == nil && len(news.Parts) > 0 {
		err = w.k.send(Reply{List: &news})
	}
	return err
}

func (w *listWatcher) pushPage() error {
	var page *todo.Page
	if !w.l.ask(func() { page = w.l.t.Page(time.Now()) }) {
		return errors.New("The list is no longer kept here")
	}
	data, err := json.Marshal(page)
	if err != nil {
		return err
	}
	if sum := sha256.Sum256(data); sum != w.has["page"] {
		w.has["page"] = sum
		return w.k.send(Reply{Page: &ListPage{w.l.id, page}})
	}
	return nil
}

func (w *listWatcher) run() {
	defer w.l.post(func() {
		delete(w.l.watchers, w)
		w.l.unwatched = time.Now()
	})
	for {
		select {
		case <-w.stop:
			return
		case <-w.l.over:
			return
		case <-w.news:
			if err := w.push(); err != nil {
				select {
				case <-w.stop: // it left meanwhile
					return
				default:
				}
				slog.Warn("a to-do list was not sent", "error", err)
				select {
				case <-w.stop:
					return
				case <-time.After(5 * time.Second):
				}
			}
		}
	}
}

// listCall does what a client wants of the lists. It can take a while.
func (k *conn) listCall(c *Call, r *Reply) error {
	ls := k.s.lists
	if ls == nil {
		return errors.New("This server keeps no to-do lists")
	}
	if c.Do == "lists" {
		r.Lists = []ListInfo{}
		for _, l := range ls.each() {
			i := ListInfo{ID: l.id, Project: l.wish().Project}
			if l.ask(func() { i.Open = todo.OpenCount(todo.Parse(l.t.Text())) }) {
				r.Lists = append(r.Lists, i)
			}
		}
		return nil
	}
	l := ls.find(c.Key)
	if c.Do == "list" && c.For != nil {
		var err error
		if l, err = ls.open(*c.For); err != nil {
			return err
		}
	}
	if l == nil {
		return errors.New("There is no such to-do list here")
	}
	switch c.Do {
	case "list":
		r.Key = l.id
		k.watchList(l, false)
	case "list-page":
		r.Key = l.id
		k.watchList(l, true)
	case "list-work":
		w := &ListWork{}
		var err error
		if !l.ask(func() {
			w.Text, w.Session, err = l.t.Work(c.Request, c.Text)
			w.Cwd = cmp.Or(l.t.Folder, claude.Home)
		}) {
			return errors.New("The list is no longer kept here")
		}
		path := ""
		if w.Session != "" {
			path = claude.FindTranscript(w.Session)
		}
		if w.Session = ""; path != "" {
			if i, err := claude.ReadInfo(path); err == nil && claude.IsDir(i.Cwd) {
				w.Session, w.Cwd, w.Title = i.ID, i.Cwd, i.DisplayTitle()
			}
		}
		r.Work = w
		return err
	case "list-do":
		if c.Action == nil {
			return errors.New("Nothing to do to the list")
		}
		err := errors.New("The list is no longer kept here")
		l.ask(func() { err = l.t.Do(*c.Action); l.changed = true })
		if w := k.listWatcher(l); w != nil { // what came of it comes before the answer
			w.push()
		}
		return err
	case "list-history":
		l.ask(func() { r.History = l.t.History(c.Text) })
	default:
		return fmt.Errorf("Unknown call %q", c.Do)
	}
	return nil
}

func (k *conn) listWatcher(l *list) *listWatcher {
	k.listMu.Lock()
	defer k.listMu.Unlock()
	return k.lists[l.id]
}

// watchList sends the client the list from now on: all of it first, also if it has it already.
func (k *conn) watchList(l *list, page bool) {
	w := &listWatcher{l: l, k: k, page: page, news: make(chan struct{}, 1), stop: make(chan struct{}), has: map[string][32]byte{}}
	k.listMu.Lock()
	defer k.listMu.Unlock()
	if k.gone {
		return
	}
	if old := k.lists[l.id]; old != nil {
		close(old.stop)
	}
	if k.lists == nil {
		k.lists = map[string]*listWatcher{}
	}
	k.lists[l.id] = w
	l.post(func() {
		l.watchers[w] = true
		w.wake()
	})
	go w.run()
}

func (k *conn) leaveList(id string) {
	k.listMu.Lock()
	defer k.listMu.Unlock()
	if w := k.lists[id]; w != nil {
		close(w.stop)
		delete(k.lists, id)
	}
}

// leaveLists is for a client that is gone.
func (k *conn) leaveLists() {
	k.listMu.Lock()
	defer k.listMu.Unlock()
	k.gone = true
	for id, w := range k.lists {
		close(w.stop)
		delete(k.lists, id)
	}
}
