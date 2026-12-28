package ui

import (
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/markdown"
	"claude-terminus/internal/server"
)

// Sessions in the server (internal/server): they go on without a window. The conversation shows a
// copy of the session; what the user does goes to the server, and all that comes of it comes back.

// keepRunning is whether the sessions of new tabs run in the server; keepSetting is what the
// Preferences say of it.
var keepRunning, keepSetting bool

func setKeepRunning(on bool) {
	keepSetting = on
	keepBoot.Store(on)
	keepRunning = on || os.Getenv("TERMINUS_KEEP_RUNNING") == "1"
}

// link is the app's connection to the server.
type link struct {
	mu     sync.Mutex
	client *server.Client
	far    sync.Map // key of a session -> *far

	follows *server.Client // the one that tells us of all its sessions
	over    atomic.Pointer[server.Overview]
	vaults  sync.Map    // ID -> *farVault
	lists   sync.Map    // ID -> *farList
	listing atomic.Bool // it connects again for them
	saying  sync.Mutex  // present

	told   map[string]string // the notices shown, with their notification's name; for the main loop
	toldAt map[string]int64  // and those that were not to be shown

	// Of another computer's server (computers.go):
	way    []string // to it, by this computer's server; nil: that one itself
	name   string
	tabs   sync.Map      // *far -> true: those that wait for the connection too
	trying bool          // to connect again
	now    chan struct{} // at once, please
	err    error         // why it failed
	failed time.Time
	gone   bool   // removed
	made   func() // called for each new connection
}

// overview is what the server last said of all its sessions; nil: nothing yet, or the app has no
// server. The first time asks it to tell, which can take a moment.
func (l *link) overview() *server.Overview {
	l.mu.Lock()
	k := l.client
	ask := k != nil && l.follows != k
	if ask {
		l.follows = k
	}
	l.mu.Unlock()
	if k == nil {
		return nil
	}
	if ask {
		if _, err := k.Call(server.Call{Do: "follow"}); err != nil {
			slog.Warn("no overview from the server", "error", err)
		}
	}
	return l.over.Load()
}

var appBuild = server.Build() // of this app, also once a newer one is in its place

// to gives the connection, and makes it if there is none. It can take a while.
func (l *link) to() (*server.Client, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.client != nil {
		return l.client, nil
	}
	if l.way != nil {
		return l.toRemote()
	}
	k, err := server.Local(appBuild, startServer, l.news, l.lost)
	if err != nil {
		slog.Error("no server", "error", err)
		return nil, err
	}
	l.client = k
	go l.arrived()
	if server.Older(k.Build, appBuild) {
		go l.renew(k)
	}
	return k, nil
}

// arrived is for a new connection: what the server has to tell, and to be told, at once.
func (l *link) arrived() {
	l.overview()
	l.present()
	l.getNotices()
	if l.way == nil {
		l.getSpaces()
		l.getClaude()
		idle(theApp.listsMoved)
	}
	l.openLists()
}

// renew has an older server make way for this version's as soon as no session works. The
// connection is lost then, and made again (lost), with the new one.
func (l *link) renew(k *server.Client) {
	for {
		time.Sleep(20 * time.Second)
		l.mu.Lock()
		current := l.client == k
		l.mu.Unlock()
		if !current {
			return
		}
		if _, err := k.Call(server.Call{Do: "retire", Now: true}); err == nil {
			slog.Info("the older server made way for a new one")
			return
		}
	}
}

func (l *link) news(u *server.Update, o *server.Overview) {
	if u != nil && u.List != nil {
		idle(func() { l.listNews(u.List) })
		return
	}
	if u != nil && u.Notices != nil {
		idle(func() { theApp.takeNotices(l, u.Notices.All) })
		return
	}
	if u != nil && u.Claude != nil {
		idle(func() { theApp.takeClaude(u.Claude.All) })
		return
	}
	if u != nil && u.Spaces != nil {
		if l.way == nil {
			idle(func() { theApp.takeSpaces(u.Spaces) })
		}
		return
	}
	if o != nil {
		before := l.over.Swap(o)
		l.vaultsIn(before, o)
		return
	}
	v, ok := l.far.Load(u.Key)
	if !ok {
		return
	}
	f := v.(*far)
	for _, r := range u.Rows {
		if r.Text != nil && r.Text.Whole {
			markdown.Render(r.Text.Text, f.cwd) // for the files it finds, which are kept
		}
	}
	f.c.later(func() { f.apply(u) })
}

// lost connects again: the server may have ended, or been replaced.
func (l *link) lost() {
	l.mu.Lock()
	l.client = nil
	l.over.Store(nil)
	l.mu.Unlock()
	if l.hasLists() {
		l.listsAgain()
	}
	if l.way != nil { // its sessions go on, and what shows stays until then
		l.again()
		return
	}
	l.far.Range(func(_, v any) bool {
		f := v.(*far)
		f.c.later(func() {
			if !f.c.closed {
				f.first, f.c.proc = false, nil // claude is started again if it ended with the server
				f.open()
			}
		})
		return true
	})
}

// far is a conversation's session in the server.
type far struct {
	c      *Conversation
	link   *link
	key    string // names the session there; set once it is open
	cwd    string
	mirror server.Mirror
	shells map[int]*shellRow
	first  bool        // the first update came
	card   func()      // takes the card away that says claude stopped
	away   bool        // that card says that there is no connection
	order  chan func() // calls go to the server in the order they were made
}

// toServer has the server open the session, which may run there already.
func (c *Conversation) toServer() {
	l := &theApp.link
	if c.computer != nil {
		l = &c.computer.link
	}
	f := &far{c: c, link: l, cwd: c.filesFrom(), shells: map[int]*shellRow{}, order: make(chan func(), 64)}
	f.mirror = server.Mirror{S: c.S, Screen: f}
	c.far, c.S.Far = f, f
	l.tabs.Store(f, true)
	go func() {
		for do := range f.order {
			do()
		}
	}()
	f.open()
}

func (f *far) open() {
	c := f.c
	o := &server.Open{ID: c.S.ID, Resume: c.computer == nil && (c.resume || c.Resumable()), Title: c.S.Title, Color: c.S.Color, Mode: c.S.Mode,
		NoThinking: c.S.NoThinking, Icon: c.iconNow(), List: c.mainList(), Setup: f.setup()}
	if !o.Resume { // (another computer's server looks itself)
		o.Fork, o.At = c.fork, c.at
	}
	epoch, seq := f.mirror.Has()
	f.order <- func() {
		k, err := f.link.to()
		if err != nil && c.computer != nil {
			c.later(func() { f.offline(err) })
			f.link.again()
			return
		}
		var r *server.Reply
		if err == nil {
			r, err = k.Call(server.Call{Do: "open", Open: o})
		}
		if err == nil {
			f.key = r.Key
			f.link.far.Store(f.key, f)
			_, err = k.Call(server.Call{Do: "watch", Key: f.key, Epoch: epoch, Seq: seq})
		}
		if err != nil && !(c.computer != nil && errors.Is(err, server.ErrLost)) { // (then it is opened again)
			c.later(func() { f.failed("The session could not be opened.", err) })
		}
	}
}

func (f *far) setup() server.Setup {
	c := f.c
	if c.computer != nil {
		return server.Setup{Cwd: c.S.Cwd, Account: c.Account, Model: c.model, Effort: c.effort, Dirs: c.dirs}
	}
	return server.Setup{Cwd: c.S.Cwd, Account: c.Account, Model: c.model, Effort: c.effort, Dirs: c.dirs, Allow: c.allow,
		Env: c.vaultEnv(), Vault: c.vaultCommand(), MCP: c.terminusMCP()}
}

// call asks the server for something. done, if any, is called in the main loop when it went well;
// an error shows in the conversation.
func (f *far) call(call server.Call, done func(*server.Reply)) {
	f.try(call, func(r *server.Reply, err error) {
		switch {
		case err != nil:
			f.c.Note(err.Error(), true)
		case done != nil:
			done(r)
		}
	})
}

func (f *far) try(call server.Call, done func(*server.Reply, error)) {
	if f.c.closed {
		return
	}
	f.order <- func() {
		k, err := f.link.to()
		var r *server.Reply
		if err == nil {
			call.Key = f.key
			r, err = k.Call(call)
		}
		f.c.later(func() {
			if !f.c.closed {
				done(r, err)
			}
		})
	}
}

// failed shows that claude doesn't run, and why.
func (f *far) failed(title string, err error) {
	c := f.c
	if c.closed {
		return
	}
	c.proc, c.loading = nil, false
	f.stopped(title, err.Error())
}

func (f *far) stopped(title, text string) {
	if f.card != nil {
		return
	}
	c := f.c
	var body = wrapped(text, "dim-label")
	body.SetVisible(text != "")
	r := c.card(title, body, "Start Again", func() {
		f.unstop()
		if f.first {
			c.start()
		} else {
			f.open()
		}
		c.Focus()
	})
	f.card = func() { c.list.Remove(r) }
}

func (f *far) unstop() {
	if f.card != nil {
		f.card()
		f.card, f.away = nil, false
	}
}

// start has claude started there, or finds it running. (Conversation.start looked before whether
// it can be.)
func (f *far) start() {
	c := f.c
	setup := f.setup()
	f.try(server.Call{Do: "start", Setup: &setup}, func(_ *server.Reply, err error) {
		if err != nil {
			f.failed("Claude could not be started.", err)
			return
		}
		c.proc = f
		f.unstop()
		if c.vault != nil {
			c.vault.Want()
		}
		if text := c.first; text != "" {
			c.first = ""
			if c.entry.text() == text { // else the user is changing it
				c.entry.set("", true)
				c.send(text)
			}
		}
		c.Changed()
	})
}

func (f *far) restart() {
	setup := f.setup()
	f.call(server.Call{Do: "reload", Setup: &setup, Now: true}, nil)
}

// end lets go of the session, which goes on, or closes it. The returned function waits for that.
func (f *far) end(leave bool) (wait func()) {
	over := make(chan struct{})
	do := "close"
	if leave {
		do = "unwatch"
	}
	f.order <- func() {
		defer close(over)
		f.link.far.Delete(f.key)
		f.link.tabs.Delete(f)
		if f.key == "" {
			return
		}
		if f.link.way != nil {
			f.link.tell(server.Call{Do: do, Key: f.key}) // only if it is connected
		} else if k, err := f.link.to(); err == nil {
			k.Call(server.Call{Do: do, Key: f.key})
		}
	}
	close(f.order)
	return func() {
		select {
		case <-over:
		case <-time.After(6 * time.Second):
		}
	}
}

// apply takes the server's news in.
func (f *far) apply(u *server.Update) {
	c := f.c
	if c.closed {
		return
	}
	color := c.S.Color
	if epoch, _ := f.mirror.Has(); c.computer != nil && epoch != u.Epoch {
		f.first = false // its server may have been started again
	}
	f.mirror.Apply(u)
	f.cwd = c.filesFrom()
	st := &f.mirror.State
	if c.S.Color != color || !f.first {
		c.showColor()
	}
	if !f.first {
		f.first = true
		c.loading = false
		if st.State != "" && c.computer != nil {
			c.proc = f
			f.unstop()
		} else if st.State != "" { // it ran before we came
			c.vaultNow()
			f.start() // with the AWS Vault that the settings say now
		} else if !st.Starting {
			c.start()
		}
	}
	if c.computer != nil {
		c.vault = nil
		if st.Vault != "" {
			c.vault = f.link.vault(st.Vault, "")
		}
	}
	c.takeIcon(st.Icon)
	switch {
	case st.State != "" && c.proc == nil && f.card != nil: // a prompt started it, maybe one from another device
		c.proc = f
		f.unstop()
	case st.State == "" && !st.Starting && c.proc != nil:
		c.proc = nil
		f.stopped("Claude stopped.", "")
	}
}

// --- as the conversation's process --------------------------------------------------

// Stop ends claude there, for another one to have the session.
func (f *far) Stop() { f.call(server.Call{Do: "stop"}, nil) }

// Wait waits until what was asked before is done.
func (f *far) Wait(d time.Duration) {
	over := make(chan struct{})
	f.order <- func() { close(over) }
	select {
	case <-over:
	case <-time.After(d):
	}
}

// --- what the user does: claude.Far -------------------------------------------------

func (f *far) Do(do, text string) { f.call(server.Call{Do: do, Text: text}, nil) }

func (f *far) Query(subtype string, fields map[string]any, done func(json.RawMessage, error)) {
	key := f.key
	go func() { // not in the queue: an answer can take long
		k, err := f.link.to()
		var r *server.Reply
		if err == nil {
			r, err = k.Call(server.Call{Do: "query", Key: key, Text: subtype, Fields: fields})
		}
		f.c.later(func() {
			if err != nil {
				done(nil, err)
			} else {
				done(r.Result, nil)
			}
		})
	}()
}

func (f *far) Prompt(text string, images []claude.Image) {
	f.prompt(&server.Prompt{Key: newID(), Text: text}, images, f.c.computer != nil)
}

// prompt sends a prompt; with again, once more if the connection was lost: by its key, the server
// knows whether it came already.
func (f *far) prompt(p *server.Prompt, images []claude.Image, again bool) {
	p.Images = nil
	var media []string
	for _, i := range images {
		p.Images, media = append(p.Images, i.Data), append(media, i.MediaType)
	}
	f.try(server.Call{Do: "prompt", Prompt: p, Media: media}, func(_ *server.Reply, err error) {
		if err == nil {
			return
		}
		if again && errors.Is(err, server.ErrLost) {
			f.prompt(p, images, false)
			return
		}
		c, text := f.c, p.Text
		c.Note("The message was not sent: "+err.Error(), true)
		if c.entry.empty() && len(c.images) == 0 { // so that it can be sent again
			c.setPrompt(text, true)
			c.images = images
			c.showImages()
		}
	})
}

func (f *far) Settle(p *claude.Permission, do, message string, always bool, answers map[string]string) {
	f.call(server.Call{Do: do, Request: p.ID, Text: message, Always: always, Answers: answers}, nil)
}

// --- what the server shows: server.Screen -------------------------------------------

func (f *far) ToolCall(a *claude.Activity)           { f.c.ToolCall(a) }
func (f *far) ToolDone(a *claude.Activity)           { f.c.ToolDone(a) }
func (f *far) Ask(p *claude.Permission)              { f.c.Ask(p) }
func (f *far) Settled(p *claude.Permission)          { f.c.Settled(p) }
func (f *far) Note(text string, isError bool)        { f.c.Note(text, isError) }
func (f *far) Changed()                              { f.c.Changed() }
func (f *far) Finished()                             { f.c.Finished() }
func (f *far) Failed()                               { f.c.Failed() }
func (f *far) Loaded()                               { f.c.ease() }
func (f *far) AssistantText(id, text string, w bool) { f.c.AssistantText(id, text, w) }
func (f *far) Said(id string, t *server.Text)        { f.c.said(id, t.Text, t.Time, t.Whole) }

func (f *far) Reset() {
	f.shells, f.card, f.away, f.c.running = map[int]*shellRow{}, nil, false, nil
	f.c.Reset()
}

func (f *far) Prompted(p *server.Prompt) {
	f.c.turnFrom = len(f.c.answers)
	f.c.addPrompt(p.Text, p.Images)
}

func (f *far) Shelled(n int, s *server.Shell) {
	c, r := f.c, f.shells[n]
	if !s.Running {
		if r == nil {
			r = newShellRow(s.Command)
			c.add(r)
		} else if c.running == r {
			focused := r.input.StateFlags()&gtk.StateFlagFocusWithin != 0
			c.running, r.cmd = nil, nil
			if focused {
				c.entry.GrabFocus()
			}
		}
		delete(f.shells, n)
		r.finish(s.Out, s.Err)
		return
	}
	if r == nil {
		focused := c.entry.StateFlags()&gtk.StateFlagFocusWithin != 0
		r = c.liveShell(s.Command)
		f.shells[n], c.running = r, r
		if focused {
			c.Focus()
		}
	}
	r.cmd = &farShell{f, s}
	r.update()
}

// farShell is a ! command that runs in the server.
type farShell struct {
	f *far
	s *server.Shell
}

func (s *farShell) Text(int) string  { return s.s.Out } // the server gives as much as shows
func (s *farShell) Hidden() bool     { return s.s.Hidden }
func (s *farShell) Type(text string) { s.f.Do("type", text) }
func (s *farShell) Interrupt()       { s.f.Do("stop-shell", "") }
func (s *farShell) Hangup()          {}

// tell has the server do something with a session that has no tab here.
func (l *link) tell(call server.Call) error {
	l.mu.Lock()
	k := l.client
	l.mu.Unlock()
	if k == nil {
		if l.way != nil {
			return errors.New("There is no connection to " + l.name)
		}
		return errors.New("The app is not connected to its server")
	}
	_, err := k.Call(call)
	return err
}
