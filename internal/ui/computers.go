package ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/running"
	"claude-terminus/internal/server"
)

// Other computers, whose server this app was paired with (devices.go there made the link): their
// sessions are in Running and in Open a Session, and can have tabs here. Such a tab knows nothing of
// that computer's files, and closing it leaves the session as it is.

type computer struct {
	*server.Remote
	link    link
	about   atomic.Pointer[server.Computer]
	running atomic.Pointer[[]*running.Session] // nil: not known
	asking  atomic.Bool
}

func newComputer(r *server.Remote) *computer {
	c := &computer{Remote: r}
	c.link.remote, c.link.now = r, make(chan struct{}, 1)
	c.link.made = func() { // what is there shows with its home folder
		if _, err := c.itself(); err == nil {
			c.link.eachTab(func(f *far) { f.c.OnChange() })
		}
	}
	return c
}

// id names it in what is saved: it stays when it is paired again.
func (c *computer) id() string { return c.Fingerprint }

func computersFile() string {
	return filepath.Join(claude.StateHome(), "claude-terminus", "computers.json")
}

func (a *App) loadComputers() {
	var all []*server.Remote
	if data, err := os.ReadFile(computersFile()); err == nil {
		if err := json.Unmarshal(data, &all); err != nil {
			slog.Error("cannot read the other computers", "error", err)
		}
	}
	for _, r := range all {
		if r != nil {
			a.computers = append(a.computers, newComputer(r))
		}
	}
}

func (a *App) saveComputers() error {
	all := []*server.Remote{}
	for _, c := range a.computers {
		all = append(all, c.Remote)
	}
	data, err := json.MarshalIndent(all, "", " ")
	if err != nil {
		return err
	}
	return claude.WriteFile(computersFile(), data, 0o600) // it has what lets us in
}

func (a *App) computer(id string) *computer {
	for _, c := range a.computers {
		if c.id() == id {
			return c
		}
	}
	return nil
}

// addComputer takes a computer in that was just paired, in the place of an earlier pairing.
func (a *App) addComputer(r *server.Remote) error {
	if r.Name == "" {
		r.Name = "Computer"
	}
	name := r.Name
	for n := 2; r.Name == hostName() || slices.ContainsFunc(a.computers, func(c *computer) bool { return c.Name == r.Name && c.id() != r.Fingerprint }); n++ {
		r.Name = fmt.Sprintf("%s %d", name, n)
	}
	if old := a.computer(r.Fingerprint); old != nil {
		old.link.mu.Lock()
		*old.Remote = *r
		old.link.err = nil
		k := old.link.client
		old.link.mu.Unlock()
		if k != nil {
			k.Close() // and connects again
		}
		old.link.retry()
		return a.saveComputers()
	}
	a.computers = append(a.computers, newComputer(r))
	return a.saveComputers()
}

// removeComputer forgets it, and has it forget us if it can be told.
func (a *App) removeComputer(c *computer) error {
	a.computers = slices.DeleteFunc(a.computers, func(o *computer) bool { return o == c })
	l := &c.link
	go func() {
		l.mu.Lock()
		k := l.client
		l.gone = true
		l.mu.Unlock()
		if k != nil {
			k.Call(server.Call{Do: "leave"})
			k.Close()
		}
		l.retry() // its tabs say that it is gone
	}()
	return a.saveComputers()
}

func hostName() string {
	name, _ := os.Hostname()
	name, _, _ = strings.Cut(name, ".")
	return name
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

// toRemote is to for another computer. mu is held.
func (l *link) toRemote() (*server.Client, error) {
	switch {
	case l.gone:
		return nil, errRemoved
	case l.err != nil && time.Since(l.failed) < restAfter:
		return nil, l.err
	}
	k, err := l.remote.Connect(l.news, l.lost)
	if err != nil {
		l.err, l.failed = err, time.Now()
		return nil, err
	}
	slog.Info("connected to another computer", "name", l.remote.Name)
	l.client, l.err = k, nil
	go l.made()
	return k, nil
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
					if f.first && f.c.proc == nil { // as it was before
						f.stopped("Claude stopped.", "")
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

const computersText = "Their Claude sessions are in Running and in Open a Session, and open in tabs here."

type computersGroup struct {
	*adw.PreferencesGroup
	a    *App
	over gtk.Widgetter // dialogs go over it
	rows map[*computer]*adw.ActionRow
	gone bool
}

func newComputersGroup(a *App) *computersGroup {
	g := &computersGroup{PreferencesGroup: adw.NewPreferencesGroup(), a: a, rows: map[*computer]*adw.ActionRow{}}
	g.SetTitle("Other Computers")
	g.SetDescription(computersText)
	add := adw.NewActionRow()
	add.SetTitle("Add a Computer…")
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
			r.AddSuffix(iconButton("user-trash-symbolic", "Remove this computer", func() { g.remove(c) }))
			g.rows[c] = r
			g.PreferencesGroup.Add(r)
		}
		if text := escape(c.link.state()); r.Subtitle() != text {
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
	if !l.mu.TryLock() {
		return "Connecting…"
	}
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
		if err := g.a.removeComputer(c); err != nil {
			warn("cannot save the other computers", err)
		}
		g.fill()
	})
	a.Present(g.over)
}

// add asks for the link of the other computer; problem is what was wrong with the last one.
func (g *computersGroup) add(problem string) {
	text := "On the other computer, open Claude Terminus' Preferences, turn on “Let other devices connect”, choose “Pair a Device…” and copy the link. Without the app there: terminus-server pair. Paste the link here."
	if problem != "" {
		text = problem + "."
	}
	entry := gtk.NewEntry()
	entry.SetPlaceholderText("terminus://pair?…")
	entry.SetActivatesDefault(true)
	d := adw.NewAlertDialog("Add a Computer", text)
	d.SetExtraChild(entry)
	d.AddResponse("cancel", "Cancel")
	d.AddResponse("add", "Add")
	d.SetResponseAppearance("add", adw.ResponseSuggested)
	d.SetDefaultResponse("add")
	d.SetCloseResponse("cancel")
	d.ConnectResponse(func(r string) {
		if r != "add" || g.gone {
			return
		}
		l, err := server.ParseLink(strings.TrimSpace(entry.Text()))
		if err != nil {
			idle(func() { g.add(err.Error()) })
			return
		}
		g.SetDescription("Connecting to " + escape(l.Name) + "…")
		go func() {
			remote, err := server.Pair(l, hostName())
			idle(func() {
				if err == nil { // also when the Preferences were closed meanwhile
					err = g.a.addComputer(remote)
				}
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
			})
		}()
	})
	d.Present(g.over)
	entry.GrabFocus()
}

// ask asks them all, and shows what comes of it.
func (g *computersGroup) ask() {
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
		return fmt.Errorf("There is no connection to %s", l.remote.Name)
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
	names := []string{"This Computer"}
	for _, c := range all {
		names = append(names, c.Name)
	}
	drop := gtk.NewDropDownFromStrings(names)
	drop.SetTooltipText("Where the session runs")
	drop.NotifyProperty("selected", func() {
		l.sessions, l.loading, l.problem = nil, true, ""
		if l.on = nil; drop.Selected() > 0 {
			l.on = all[drop.Selected()-1]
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
				drop.NotifyProperty("selected", func() { l.account = names[min(int(drop.Selected()), len(names)-1)] })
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
