package ui

import (
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"terminus/internal/claude"
	"terminus/internal/running"
	"terminus/internal/server"
)

// Other computers: those that this computer's server is paired with, or that are behind one of them
// (internal/server/computers.go). Their sessions are in Running and in Open a Session, and can have
// tabs here. The app talks to them through its own server. Such a tab knows nothing of that
// computer's files, and closing it leaves the session as it is.

type computer struct {
	server.Known
	link    link
	about   atomic.Pointer[server.Computer]
	running atomic.Pointer[[]*running.Session] // nil: not known
	asking  atomic.Bool
}

func newComputer(k server.Known) *computer {
	c := &computer{Known: k}
	c.link.way, c.link.name, c.link.now = k.Way, k.Name, make(chan struct{}, 1)
	c.link.made = func() { // what is there shows with its home folder
		if _, err := c.itself(); err == nil {
			c.link.eachTab(func(f *far) { f.c.OnChange() })
		}
	}
	return c
}

// id names it in what is saved: it stays when it is paired again.
func (c *computer) id() string { return c.ID }

func (a *App) computer(id string) *computer {
	for _, c := range a.computers {
		if c.id() == id {
			return c
		}
	}
	return nil
}

// takeComputers takes the list in that the server gave.
func (a *App) takeComputers(all []server.Known) {
	var now []*computer
	for _, k := range all {
		c := a.computer(k.ID)
		if c == nil {
			c = newComputer(k)
		} else if c.Name != k.Name || !slices.Equal(c.Way, k.Way) {
			c.Known = k
			c.link.mu.Lock()
			c.link.way, c.link.name, c.link.err = k.Way, k.Name, nil
			c.link.mu.Unlock()
		}
		now = append(now, c)
	}
	for i, c := range now {
		c.Use = all[i].Use
	}
	for _, c := range a.computers {
		if !slices.Contains(now, c) {
			l := &c.link
			go func() {
				l.mu.Lock()
				k := l.client
				l.gone = true
				l.mu.Unlock()
				if k != nil {
					k.Close()
				}
				l.retry() // its tabs say that it is gone
			}()
		}
	}
	a.computers = now
	a.showBells()
}

// readComputers asks the server for its list; done, if any, comes after that. Unless start, only a
// server that the app is connected to is asked.
func (a *App) readComputers(start bool, done func(error)) {
	a.askComputers(server.Call{Do: "computers"}, start, done)
}

func (a *App) askComputers(call server.Call, start bool, done func(error)) {
	go func() {
		if !start {
			a.link.mu.Lock()
			connected := a.link.client != nil
			a.link.mu.Unlock()
			if !connected {
				return
			}
		}
		r, err := a.link.ask(call)
		idle(func() {
			if err == nil {
				a.takeComputers(r.Computers)
			}
			if done != nil {
				done(err)
			}
		})
	}()
}

// ask reads what the computer has to say of itself and of what runs there, and then calls done in
// the main loop. While it is not to be reached, that is tried from time to time only.
func (c *computer) ask(done func()) {
	if !c.asking.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer idle(done)
		defer c.asking.Store(false)
		r, err := c.call(server.Call{Do: "running"})
		if err != nil {
			c.running.Store(nil)
			return
		}
		for _, s := range r.Running {
			s.Host, s.Far = c.Name, c.id()
		}
		c.link.overview()
		c.running.Store(&r.Running)
	}()
}

func (c *computer) call(call server.Call) (*server.Reply, error) {
	k, err := c.link.to()
	if err != nil {
		return nil, err
	}
	return k.Call(call)
}

// itself is what there is to know to start a session there. It can take a while.
func (c *computer) itself() (*server.Computer, error) {
	if about := c.about.Load(); about != nil {
		return about, nil
	}
	r, err := c.call(server.Call{Do: "computer"})
	if err != nil {
		return nil, err
	}
	if r.Computer == nil {
		return nil, errors.New("The other computer did not say what it has")
	}
	c.about.Store(r.Computer)
	return r.Computer, nil
}

// shortPath is a path there with ~ for the home folder there.
func (c *computer) shortPath(path string) string {
	about := c.about.Load()
	if about == nil {
		return path
	}
	if path == about.Home {
		return "~"
	}
	if rest, ok := strings.CutPrefix(path, about.Home+"/"); ok {
		return "~/" + rest
	}
	return path
}

// fullPath is the opposite, for what the user types.
func (c *computer) fullPath(path string) string {
	if about := c.about.Load(); about != nil && (path == "~" || strings.HasPrefix(path, "~/")) {
		path = about.Home + path[1:]
	}
	if len(path) > 1 {
		path = strings.TrimRight(path, "/")
	}
	return path
}

// --- the connection ---------------------------------------------------------------------

var errRemoved = errors.New("This computer was removed in the Preferences")

const restAfter = 5 * time.Second // after a failure, all who ask get it again for so long

// toRemote is to for another computer. making is held.
func (l *link) toRemote() (*server.Client, error) {
	l.mu.Lock()
	gone, before, rests := l.gone, l.err, time.Since(l.failed) < restAfter
	l.mu.Unlock()
	switch {
	case gone:
		return nil, errRemoved
	case before != nil && rests:
		return nil, before
	}
	k, err := l.through()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.gone { // removed meanwhile
		if k != nil {
			go k.Close()
		}
		return nil, errRemoved
	}
	if err != nil {
		l.err, l.failed = err, time.Now()
		return nil, err
	}
	slog.Info("connected to another computer", "name", l.name)
	l.client, l.err = k, nil
	go l.arrived()
	go l.made()
	return k, nil
}

// through connects by way of this computer's server, which is started if it has to be.
func (l *link) through() (*server.Client, error) {
	own, err := theApp.link.to()
	if err != nil {
		return nil, err
	}
	l.mu.Lock()
	way := l.way
	l.mu.Unlock()
	k, err := server.Through(way, l.news, l.lost)
	if errors.Is(err, server.ErrOldHub) && server.Older(own.Build, appBuild) {
		err = errOldServer
	}
	return k, err
}

// again connects again, for as long as it takes and there are tabs, which then go on.
func (l *link) again() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.trying {
		return
	}
	l.trying = true
	go func() {
		pauses := []time.Duration{0, 1, 2, 5, 10, 20, 30} // seconds
		for n := 0; ; n++ {
			select {
			case <-l.now:
				n = 0
			case <-time.After(pauses[min(n, len(pauses)-1)] * time.Second):
			}
			any := false
			l.tabs.Range(func(_, _ interface{}) bool { any = true; return false })
			l.mu.Lock()
			if !any {
				l.trying = false
				l.mu.Unlock()
				return
			}
			l.err = nil
			l.mu.Unlock()
			_, err := l.to()
			l.mu.Lock()
			over := l.gone || l.client != nil // else it was lost meanwhile
			if over {
				l.trying = false
			}
			l.mu.Unlock()
			l.eachTab(func(f *far) {
				switch {
				case f.c.closed:
				case err != nil:
					f.offline(err)
				case over:
					f.unstop()
					if f.first && !f.c.runs { // as it was before
						f.stopped("The session stopped.", "")
					}
					f.open()
				}
			})
			if over {
				return
			}
		}
	}()
}

// retry has again try now.
func (l *link) retry() {
	select {
	case l.now <- struct{}{}:
	default:
	}
}

// eachTab calls do with each tab, in the main loop.
func (l *link) eachTab(do func(*far)) {
	l.tabs.Range(func(k, _ any) bool {
		f := k.(*far)
		f.c.later(func() { do(f) })
		return true
	})
}

// offline says that the session's computer is not to be reached. What it does goes on there.
func (f *far) offline(err error) {
	c := f.c
	gone := errors.Is(err, errRemoved)
	if c.closed || f.away && !gone {
		return
	}
	f.unstop()
	c.loading = false
	text := err.Error() + "."
	if !gone {
		text += " This is tried again and again."
	}
	r := c.card("No connection to "+c.computer.Name, wrapped(text, "dim-label"), "Try Now", f.link.retry)
	f.card, f.away = func() { c.list.Remove(r) }, true
}

// --- in the Preferences -------------------------------------------------------------------

const computersText = "Other computers that run sessions. Theirs are in Running and in Open a Session, and open in tabs here. The computers one of them is paired with come with it."

type computersGroup struct {
	*adw.PreferencesGroup
	a    *App
	over gtk.Widgetter // dialogs go over it
	rows map[*computer]*adw.ActionRow
	gone bool

	tokens []server.Token // the Claude logins that can be lent; nil until asked
}

func newComputersGroup(a *App) *computersGroup {
	g := &computersGroup{PreferencesGroup: adw.NewPreferencesGroup(), a: a, rows: map[*computer]*adw.ActionRow{}}
	g.SetTitle("Hosts")
	g.SetDescription(computersText)
	add := adw.NewActionRow()
	add.SetTitle("Add a Host…")
	add.SetActivatable(true)
	add.AddSuffix(gtk.NewImageFromIconName("go-next-symbolic"))
	add.ConnectActivated(func() { g.add("") })
	g.Add(add)
	g.fill()
	return g
}

// follow shows how the connections are, until the Preferences close.
func (g *computersGroup) follow() {
	tick := func() bool {
		if !g.gone {
			g.ask()
		}
		return !g.gone
	}
	tick()
	after(3000, tick)
}

func (g *computersGroup) fill() {
	for _, c := range g.a.computers {
		r := g.rows[c]
		if r == nil {
			r = adw.NewActionRow()
			r.SetTitle(escape(c.Name))
			if c.Via == "" {
				r.AddSuffix(iconButton("emblem-system-symbolic", "What it is for", func() { g.showKind(c) }))
				r.AddSuffix(iconButton("user-trash-symbolic", "Remove this host", func() { g.remove(c) }))
			}
			g.rows[c] = r
			g.PreferencesGroup.Add(r)
		}
		text := escape(c.link.state())
		if c.Via != "" {
			text += ". Through " + escape(c.Via)
		} else {
			text = useText(c.Known, g.tokens) + ". " + text
		}
		if r.Subtitle() != text {
			r.SetSubtitle(text)
		}
	}
	for c, r := range g.rows {
		if !slices.Contains(g.a.computers, c) {
			g.Remove(r)
			takeApart(r)
			delete(g.rows, c)
		}
	}
}

// state says how the connection is.
func (l *link) state() string {
	if !l.making.TryLock() {
		return "Connecting…"
	}
	l.making.Unlock()
	l.mu.Lock()
	defer l.mu.Unlock()
	switch {
	case l.client != nil:
		return "Connected"
	case l.err != nil:
		return l.err.Error()
	}
	return "Not connected"
}

func (g *computersGroup) remove(c *computer) {
	a := adw.NewAlertDialog("Remove “"+c.Name+"”?", "Its sessions stay there. To use them here again, pair it again.")
	a.AddResponse("cancel", "Cancel")
	a.AddResponse("remove", "Remove")
	a.SetResponseAppearance("remove", adw.ResponseDestructive)
	a.SetCloseResponse("cancel")
	a.ConnectResponse(func(r string) {
		if r != "remove" {
			return
		}
		g.a.askComputers(server.Call{Do: "forget-computer", Text: c.id()}, true, func(err error) {
			switch {
			case err != nil:
				g.a.active().say("“"+c.Name+"” Wasn't Removed", err.Error())
			case !g.gone:
				g.fill()
			}
		})
	})
	a.Present(g.over)
}

// add asks for the link of the other computer; problem is what was wrong with the last one.
func (g *computersGroup) add(problem string) {
	text := "On the other computer, open Terminus' Preferences, turn on “Let other devices connect”, choose “Pair a Device…” and copy the link. Without the app there: terminus-server pair. Paste the link here."
	if problem != "" {
		text = problem + "."
	}
	entry := gtk.NewEntry()
	entry.SetPlaceholderText("terminus://pair?…")
	entry.SetActivatesDefault(true)
	d := adw.NewAlertDialog("Add a Host", text)
	kind := newKindChoice(newUse)
	box := vbox(12)
	box.Append(entry)
	box.Append(kind)
	d.SetExtraChild(box)
	d.AddResponse("cancel", "Cancel")
	d.AddResponse("add", "Add")
	d.SetResponseAppearance("add", adw.ResponseSuggested)
	d.SetDefaultResponse("add")
	d.SetCloseResponse("cancel")
	d.ConnectResponse(func(r string) {
		if r != "add" || g.gone {
			return
		}
		link := strings.TrimSpace(entry.Text())
		l, err := server.ParseLink(link)
		if err != nil {
			idle(func() { g.add(err.Error()) })
			return
		}
		g.SetDescription("Connecting to " + escape(l.Name) + "…")
		use := kind.use()
		g.a.askComputers(server.Call{Do: "add-computer", Text: link, Use: &use}, true, func(err error) {
			if g.gone {
				return
			}
			g.SetDescription(computersText)
			if err != nil {
				g.add(err.Error())
				return
			}
			g.fill()
			g.ask()
			g.a.needToken(g.over, use)
		})
	})
	d.Present(g.over)
	entry.GrabFocus()
}

// ask asks them all, and shows what comes of it.
func (g *computersGroup) ask() {
	if slices.ContainsFunc(g.a.computers, func(c *computer) bool { return c.Lends }) {
		go func() {
			if r, err := g.a.link.ask(server.Call{Do: "claude-token"}); err == nil {
				idle(func() { g.tokens = append([]server.Token{}, r.Tokens...) })
			}
		}()
	}
	g.a.readComputers(len(g.a.computers) > 0, func(error) {
		if !g.gone {
			g.fill()
		}
	})
	for _, c := range g.a.computers {
		c.ask(func() {
			if !g.gone {
				g.fill()
			}
		})
	}
}

// --- in Running ---------------------------------------------------------------------------

// endThere stops a session of any app on another computer. closed: its server was told to close it,
// which takes a moment.
func (l *link) endThere(s *running.Session, force, closed bool) error {
	l.mu.Lock()
	k := l.client
	l.mu.Unlock()
	if k == nil {
		return fmt.Errorf("There is no connection to %s", l.name)
	}
	if closed && !force {
		time.Sleep(3 * time.Second)
	}
	r, err := k.Call(server.Call{Do: "end", Pid: s.Pid, Text: s.ID, Now: force})
	if err == nil && r.Stays {
		return running.ErrStays
	}
	return err
}

// --- in Open a Session --------------------------------------------------------------------

// chooseComputer lets the user pick whose sessions to open, if there are other computers.
func (l *launcher) chooseComputer() {
	all := l.w.app.computers
	if len(all) == 0 {
		return
	}
	names := []string{"All Computers", "This Computer"}
	for _, c := range all {
		names = append(names, c.Name)
	}
	drop := gtk.NewDropDownFromStrings(names)
	drop.SetTooltipText("Where the session runs")
	onProperty(drop, "selected", func() {
		l.sessions, l.loading, l.problem = nil, true, ""
		n := int(drop.Selected())
		l.all, l.where, l.silent = n == 0, nil, nil
		if l.on = nil; n > 1 && n-2 < len(all) {
			l.on = all[n-2]
		}
		l.accounts.SetVisible(l.on == nil)
		if l.theirs != nil {
			l.bar.Remove(l.theirs)
			l.theirs = nil
		}
		if l.on != nil {
			l.account = ""
			l.loadThere()
		} else {
			l.account = l.w.Account()
			l.loadHere()
		}
		l.fill()
		l.search.GrabFocus()
	})
	l.bar.Append(drop)
	l.all = true
}

// loadAll adds the sessions of the other computers to this one's, as each answers.
func (l *launcher) loadAll() {
	l.where, l.silent = map[*claude.SessionInfo]*computer{}, nil
	l.loads++
	load, open := l.loads, l.w.app.openIDs()
	for _, on := range l.w.app.computers {
		go func() {
			_, err := on.itself()
			var r *server.Reply
			if err == nil {
				r, err = on.call(server.Call{Do: "earlier"})
			}
			idle(func() {
				if !l.all || l.loads != load { // another choice since
					return
				}
				if err != nil {
					l.silent = append(l.silent, on.Name)
					l.fillLate()
					return
				}
				for _, e := range r.Earlier {
					if slices.Contains(open, e.ID) {
						l.inTabs++
						continue
					}
					i := &claude.SessionInfo{ID: e.ID, Cwd: e.Cwd, Title: e.Title, Color: e.Color, Time: e.Time}
					l.where[i] = on
					l.sessions = append(l.sessions, i)
				}
				l.inOrder()
				l.fillLate()
			})
		}()
	}
}

// fillLate is for what comes while the user may have chosen a row already: it stays chosen.
func (l *launcher) fillLate() {
	at, first := -1, slices.IndexFunc(l.runs, func(run func()) bool { return run != nil })
	if r := l.list.SelectedRow(); r != nil {
		at = r.Index()
	}
	chosen := l.infos[at]
	l.fill()
	if at == first || at < 0 {
		return
	}
	for n, i := range l.infos {
		if i == chosen {
			at = n
		}
	}
	if at < len(l.runs) && l.runs[at] != nil {
		l.choose(at)
	}
}

func (l *launcher) inOrder() {
	slices.SortStableFunc(l.sessions, func(a, b *claude.SessionInfo) int { return b.Time.Compare(a.Time) })
}

// ofProject is whether a session is the project's. Another computer has the project's folder in the
// same place, from the home folder on.
func (l *launcher) ofProject(i *claude.SessionInfo) bool {
	cwd := i.Cwd
	if on := l.where[i]; on != nil {
		cwd = pathFrom(claude.Home, on.shortPath(cwd))
	}
	return l.w.project.Has(i.ID, cwd)
}

func (l *launcher) loadThere() {
	on, open := l.on, l.w.app.openIDs()
	go func() {
		about, err := on.itself()
		var r *server.Reply
		if err == nil {
			r, err = on.call(server.Call{Do: "earlier"})
		}
		idle(func() {
			if l.on != on {
				return
			}
			l.loading = false
			if err != nil {
				l.problem = err.Error()
				l.fill()
				return
			}
			l.home, l.inTabs = about.Home, 0
			for _, e := range r.Earlier {
				if slices.Contains(open, e.ID) {
					l.inTabs++
					continue
				}
				l.sessions = append(l.sessions, &claude.SessionInfo{ID: e.ID, Cwd: e.Cwd, Title: e.Title, Color: e.Color, Time: e.Time})
			}
			if len(about.Accounts) > 0 {
				names := append([]string{""}, about.Accounts...)
				l.theirs = gtk.NewDropDownFromStrings(append([]string{"Main"}, about.Accounts...))
				l.theirs.SetTooltipText("The Claude account to use there")
				drop := l.theirs
				onProperty(drop, "selected", func() { l.account = names[min(int(drop.Selected()), len(names)-1)] })
				l.bar.Append(drop)
			}
			l.fill()
		})
	}()
}

const recentThere = 4 // folders to start a session in

// fillThere lists what to open on another computer.
func (l *launcher) fillThere(query string) {
	defer l.selectFirst()
	on := l.on
	if l.loading {
		l.heading("Asking " + on.Name + "…")
		return
	}
	if l.problem != "" {
		l.heading(l.problem)
		return
	}
	start := func(cwd string) {
		l.add(launchRow("tab-new-symbolic", "In "+on.shortPath(cwd), "", "", ""),
			func() { l.w.openThere(on, "", cwd, "", l.account, l.place) })
	}
	sessions := l.sessions
	if path := on.fullPath(query); strings.HasPrefix(path, "/") {
		l.heading("Start a new session on " + on.Name)
		start(path)
		sessions = slices.DeleteFunc(slices.Clone(sessions), func(i *claude.SessionInfo) bool { return !strings.HasPrefix(i.Cwd, path) })
	} else if query == "" {
		l.heading("Start a new session on " + on.Name + " (or type another folder: ~/…)")
		for _, cwd := range foldersOf(l.sessions, l.home) {
			start(cwd)
		}
	} else {
		sessions, _ = ranked(l.sessions, func(i *claude.SessionInfo) int { return matchScore(i, query) })
	}
	if len(sessions) == 0 {
		l.heading("No earlier sessions found")
		return
	}
	l.heading("Open an earlier session of " + on.Name)
	for _, i := range sessions[:min(listed, len(sessions))] {
		l.add(launchRow("", i.DisplayTitle(), "", on.shortPath(i.Cwd), claude.Ago(i.Time)),
			func() { l.w.openThere(on, i.ID, i.Cwd, i.DisplayTitle(), l.account, l.place) })
	}
}

// foldersOf are the folders of the last sessions, and the home folder.
func foldersOf(sessions []*claude.SessionInfo, home string) (out []string) {
	for _, i := range sessions {
		if len(out) == recentThere {
			break
		}
		if i.Cwd != "" && i.Cwd != home && !slices.Contains(out, i.Cwd) {
			out = append(out, i.Cwd)
		}
	}
	return append(out, home)
}
