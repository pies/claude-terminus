package server

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"terminus/internal/claude"
	"terminus/internal/running"
	"terminus/internal/vault"
)

// Server has the open sessions of this computer.
type Server struct {
	start    Start
	build    string
	quit     func() // ends the program, when a newer one takes over
	mu       sync.Mutex
	sessions []*Session
	trees    trees
	closed   bool
	net      *network

	newsMu  sync.Mutex
	runs    runs
	others  *computers
	vaults  *vault.Server // nil: none
	sharing vaultShare
	icons   *iconStore
	lists   *lists // nil: none
	spaces  *spaces
	notices *notices
	mates   *mates

	vaultTold map[string]int // by vault; only for lookForNotices

	shows   atomic.Int32 // apps on this computer that show the notices
	main    *mainServer
	sharer  *sharer
	code    *claudeCode
	withApp *withApp
	tokens  *tokens
	joins   joins // computers that want to be added here

	joinMu  sync.Mutex
	joining *joining // this server, to a main one; nil: it doesn't ask

	moves sync.Map // sessions that this server moves now, from and to wherever
	moved sync.Map // that came here, and were not opened yet

	presentMu sync.Mutex
	here      map[any]bool // clients whose user is there, and other computers with such clients

	leaving atomic.Bool // a new version waits until no session works: nothing starts by itself

	limits     map[string][]claude.Limit                   // by account
	keepLimits func(account string, limits []claude.Limit) // for the apps, and for after a restart
	news       map[chan struct{}]bool                      // those who follow the overview
}

func New() *Server {
	s := &Server{start: startClaude, build: Build(), quit: func() {}, limits: map[string][]claude.Limit{}, news: map[chan struct{}]bool{}, here: map[any]bool{}}
	s.net = newNetwork(s, networkDir())
	s.others = newComputers()
	s.icons = newIconStore()
	s.spaces = newSpaces()
	s.notices = newNotices()
	s.mates = newMates()
	s.vaultTold = map[string]int{}
	s.main = newMainServer(s)
	s.tokens = newTokens()
	s.sharer = newSharer(s)
	s.code = newClaudeCode(s)
	s.withApp = &withApp{apps: map[*conn]bool{}, wait: appGone, end: func() { s.quit() }}
	return s
}

// Socket is where the apps on this computer find the server.
func Socket() string { return filepath.Join(claude.StateHome(), "terminus", "server.sock") }

// ListenLocal listens for this user's apps only.
func ListenLocal(path string) (net.Listener, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if c, err := net.Dial("unix", path); err == nil {
		c.Close()
		return nil, errors.New("A server runs already")
	}
	os.Remove(path) // left by one that was killed
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		l.Close()
		return nil, err
	}
	return l, nil
}

// Serve answers clients until the listener is closed.
func (s *Server) Serve(l net.Listener) error {
	for {
		c, err := l.Accept()
		if errors.Is(err, net.ErrClosed) {
			return nil
		}
		if err != nil {
			return err
		}
		go s.serve(c)
	}
}

// Close stops all sessions and waits for their end.
func (s *Server) Close() {
	s.unjoin()
	s.net.close()
	s.lists.close()
	if s.vaults != nil {
		s.vaults.Stop()
	}
	s.mu.Lock()
	all := s.sessions
	s.sessions, s.closed = nil, true
	s.mu.Unlock()
	var waits []func()
	for _, h := range all {
		h.mu.Lock() // for who watches it did not stop: they come back to the next server
		clear(h.watchers)
		waits = append(waits, h.closeNow())
		h.mu.Unlock()
	}
	for _, wait := range waits {
		wait()
	}
}

func (s *Server) find(key string) *Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, h := range s.sessions {
		if h.key == key {
			return h
		}
	}
	return nil
}

var sessionID = regexp.MustCompile(`^[0-9a-fA-F-]{36}$`)

func (o *Setup) check() error {
	if !filepath.IsAbs(o.Cwd) || !claude.IsDir(o.Cwd) {
		return fmt.Errorf("There is no folder %s", o.Cwd)
	}
	if o.Account != "" && !slices.Contains(claude.Accounts(), o.Account) {
		return fmt.Errorf("There is no account %q", o.Account)
	}
	return nil
}

// open opens a session, or finds it open.
func (s *Server) open(o *Open) (key string, err error) {
	if o == nil || !sessionID.MatchString(o.ID) || o.Fork != "" && !sessionID.MatchString(o.Fork) { // parts of paths
		return "", errors.New("Not a session's ID")
	}
	s.remakeTree(o.Cwd)
	if err := o.check(); err != nil {
		return "", err
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return "", errors.New("The server is stopping")
	}
	for _, h := range s.sessions {
		if h.key == o.ID || h.now.Load() == o.ID {
			s.mu.Unlock()
			if h.mu.Lock(); h.icon == nil && o.Icon.check() == nil {
				h.setIcon(o.Icon)
			}
			h.mu.Unlock()
			return h.key, nil
		}
	}
	if !o.Resume && claude.FindTranscript(o.ID) != "" { // a client elsewhere can't know
		o.Resume = true
	}
	if o.part { // from another device
		_, o.Vault = SavedVault(o.Cwd)
		if !s.main.onlyRuns() {
			o.MCP = s.mcpHere(o.List, o.ID)
		}
		o.part = false
	}
	s.moved.Delete(o.ID)
	h := newSession(*o, s.start, s.changed, s.setLimits)
	h.vaults, h.main, h.onTurn = s.vaults, s.main, func(id string) {
		s.lists.turnEnded(id)
		if h := s.byID(id); h != nil {
			s.passAsks(h)
		}
	}
	h.notices, h.programNow = s.notices, s.code.current
	h.mates, h.kin = s.mates, s.spaces.kin
	h.renamed = func(old, id string) {
		s.spaces.renamed(old, id)
		s.notices.renamed(old, id)
	}
	h.mcp = func(session string) string {
		if s.main.name() == "" {
			return ""
		}
		return s.mcpHere(o.List, session)
	}
	if h.icon = s.icons.of(o.ID); h.icon == nil && o.Icon.check() == nil {
		h.icon = o.Icon
	}
	h.mu.Lock() // a prompt waits until what came earlier is there
	s.sessions = append(s.sessions, h)
	s.mu.Unlock()
	defer s.changed()
	defer h.mu.Unlock()
	if o.Resume {
		h.load(o.ID, claude.ReadHistory(o.ID, ""))
	} else if o.Fork != "" {
		h.load(o.Fork, claude.ReadHistory(o.Fork, o.At))
		h.s.Title, h.s.Color = cmp.Or(o.Title, h.s.Title), cmp.Or(o.Color, h.s.Color)
		h.mate.about = "" // what was said so far was in the other one
		h.share()
	}
	return h.key, nil
}

// Tidy closes, from time to time, the sessions that nobody uses: an app that opens one again goes
// on where it was.
func (s *Server) Tidy(every time.Duration, times int) {
	for range time.Tick(every) {
		s.mu.Lock()
		all := slices.Clone(s.sessions)
		s.mu.Unlock()
		for _, h := range all {
			if h.unused(times) {
				s.closeSession(h)
			}
		}
	}
}

// retire ends the server for a newer one, unless that would stop something. With watched, also
// when apps show its sessions: they connect to the newer one, and go on there.
func (s *Server) retire(watched bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.used(watched) {
		return errors.New("Sessions are in use")
	}
	s.closed = true
	return nil
}

func (s *Server) inUse(watched bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.used(watched)
}

// used is called with mu held.
func (s *Server) used(watched bool) bool {
	moving := false
	s.moves.Range(func(_, _ any) bool { moving = true; return false })
	return moving || s.code.updating() || slices.ContainsFunc(s.sessions, func(h *Session) bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.inUse() || h.starting || len(h.watchers) > 0 && !watched
	})
}

func (s *Server) closeSession(h *Session) {
	s.forgetSession(h)
	h.close()
	s.changed()
}

func (s *Server) forgetSession(h *Session) {
	s.mu.Lock()
	s.sessions = slices.DeleteFunc(s.sessions, func(o *Session) bool { return o == h })
	s.mu.Unlock()
	s.mates.drop(h)
	s.changed()
}

// changed tells those who follow the overview. It is called with a session's mu held: a server's
// is taken after it, never the other way round.
func (s *Server) changed() {
	s.newsMu.Lock()
	defer s.newsMu.Unlock()
	for w := range s.news {
		select {
		case w <- struct{}{}:
		default:
		}
	}
}

// readLimits has the limits that were kept, until Claude Code reports them again.
func (s *Server) readLimits() {
	for _, account := range append([]string{""}, claude.Accounts()...) {
		if u := claude.ReadUsage(account); len(u.Limits) > 0 {
			s.limits[account] = u.Limits
		}
	}
}

func (s *Server) setLimits(account string, limits []claude.Limit) {
	s.newsMu.Lock()
	s.limits[account] = limits
	s.newsMu.Unlock()
	if s.keepLimits != nil {
		s.keepLimits(account, limits)
	}
	s.changed()
}

// listen gives a channel that tells of changes, until stop.
func (s *Server) listen() (news chan struct{}, stop func()) {
	news = make(chan struct{}, 1)
	s.newsMu.Lock()
	s.news[news] = true
	s.newsMu.Unlock()
	return news, func() {
		s.newsMu.Lock()
		delete(s.news, news)
		s.newsMu.Unlock()
	}
}

const overviewPause = 200 * time.Millisecond // between two overviews to a client

// follow calls f with the overview, now and whenever it changes, until done is closed or f fails.
func (s *Server) follow(done <-chan struct{}, f func(*Overview) error) {
	news, stop := s.listen()
	defer stop()
	for f(s.Overview()) == nil {
		select {
		case <-news:
		case <-done:
			return
		}
		select {
		case <-time.After(overviewPause): // while Claude works, a lot changes
		case <-done:
			return
		}
	}
}

// Overview is the open sessions and the limits.
func (s *Server) Overview() *Overview {
	s.newsMu.Lock()
	limits := maps.Clone(s.limits)
	s.newsMu.Unlock()
	return &Overview{Sessions: s.states(), Limits: limits, Vaults: s.vaultStates(), Differ: s.sharer.differ()}
}

func (s *Server) states() []*State {
	s.mu.Lock()
	all := slices.Clone(s.sessions)
	s.mu.Unlock()
	out := []*State{}
	for _, h := range all {
		h.mu.Lock()
		out = append(out, h.state())
		h.mu.Unlock()
	}
	return out
}

// --- one client ---------------------------------------------------------------------

const (
	maxCall    = 64 << 20         // a prompt with pictures
	writeTime  = 30 * time.Second // a client that takes nothing for so long is gone
	earlierMax = 1000             // sessions
)

type conn struct {
	s  *Server
	c  net.Conn
	mu sync.Mutex // one line at a time
	// watched has, for each session the client watches, what ends that.
	watched map[string]chan struct{}
	follows chan struct{} // ends following the overview; nil if it doesn't
	spaces  chan struct{} // the same for the projects
	notices chan struct{} // and the notices
	code    chan struct{} // and Claude Code's updates
	device  bool          // another one, not an app on this computer

	listMu sync.Mutex
	lists  map[string]*listWatcher // by the list's ID
	gone   bool
}

// serveDevice serves a connection from the network, once it has said who it is.
func (s *Server) serveDevice(c net.Conn) {
	known := sync.OnceFunc(func() { <-s.net.strange })
	defer known()
	c.SetDeadline(time.Now().Add(greetTime)) // for the TLS handshake too
	k := &conn{s: s, c: c, watched: map[string]chan struct{}{}, device: true}
	defer s.net.gone(k)
	k.serve(func() {
		known()
		c.SetDeadline(time.Time{})
	})
}

func (s *Server) serve(c net.Conn) {
	k := &conn{s: s, c: c, watched: map[string]chan struct{}{}}
	k.serve(func() {})
}

// readLine reads up to the next line's end, and fails if that is further than most.
func readLine(in *bufio.Reader, most int) ([]byte, error) {
	var line []byte
	for {
		part, err := in.ReadSlice('\n')
		if len(line)+len(part) > most {
			return nil, bufio.ErrTooLong
		}
		if err == nil && line == nil {
			return part, nil // good until the next read
		}
		line = append(line, part...)
		if err != bufio.ErrBufferFull {
			return line, err
		}
	}
}

// serve answers the client; greeted is called once it said hello as it should.
func (k *conn) serve(greeted func()) {
	s, c := k.s, k.c
	defer func() {
		for _, stop := range k.watched {
			close(stop)
		}
		if k.follows != nil {
			close(k.follows)
		}
		if k.spaces != nil {
			close(k.spaces)
		}
		if k.notices != nil {
			close(k.notices)
			if !k.device {
				s.shows.Add(-1)
			}
		}
		if k.code != nil {
			close(k.code)
		}
		s.notices.look(k, "")
		c.Close()
		s.present(k, false)
		k.leaveLists()
		s.main.gone(k)
		s.withApp.gone(k)
	}()
	in := bufio.NewReaderSize(c, 64<<10)
	known, most := false, maxCall
	if k.device {
		most = maxGreeting
	}
	for {
		line, err := readLine(in, most)
		if err != nil {
			return
		}
		var call Call
		if json.Unmarshal(line, &call) != nil {
			return // not one of our clients
		}
		if !known {
			if k.device && call.Do == "join" && call.Protocol == Protocol {
				greeted()
				k.joined(&call, in)
				return
			}
			if call.Do != "hello" || call.Protocol != Protocol {
				k.send(Reply{ID: call.ID, Protocol: Protocol, Error: "This app and the server have different versions: update both"})
				return
			}
			hello := Reply{ID: call.ID, Protocol: Protocol, Build: s.build, Code: code, Vaults: s.vaults != nil, Icons: true, Moves: true, Keeps: s.lists != nil, Projects: true, Groups: true, Notes: true, Updates: true}
			if k.device {
				if hello.Paired, err = s.net.admit(k, call.Auth); err != nil {
					k.send(Reply{ID: call.ID, Error: err.Error()})
					return
				}
			}
			known, most = true, maxCall
			greeted()
			if len(call.To) > 0 {
				k.passOn(&call, in)
				return
			}
			if k.send(hello) != nil {
				return
			}
			continue
		}
		if k.device {
			if err := call.fromDevice(); err != nil {
				if k.answer(&call, Reply{}, err) != nil {
					return
				}
				continue
			}
		}
		if k.slow(&call) {
			continue
		}
		var reply Reply
		err = k.do(&call, &reply)
		if k.answer(&call, reply, err) != nil {
			return
		}
		if call.Do == "retire" && err == nil {
			s.quit()
			return
		}
	}
}

func (c *Call) use() Use {
	if c.Use != nil {
		return *c.Use
	}
	return Use{Work: c.Work, Trust: c.Trust}
}

// fromDevice keeps another device to what is its business: how claude is started is for the apps on
// this computer to say (its environment, programs it runs), and so is who can connect. These stay as
// they are when a device changes the rest.
func (c *Call) fromDevice() error {
	switch c.Do {
	case "retire", "network", "pair", "unpair", "add-computer", "computer-kind", "claude-token", "allow-check", "forget-computer", "sharing", "share", "space-drop", "notice-shown", "with-app",
		"find-main", "own-main", "join", "join-wait", "join-done", "join-stop", "joins", "join-allow":
		return errors.New("Only an app on the computer itself can do this")
	case "start", "reload":
		if c.Setup != nil {
			c.Setup.part = true
		}
	case "open":
		if o := c.Open; o != nil {
			o.Allow, o.Env, o.MCP, o.Vault, o.part = nil, nil, "", "", true
		}
	case "list":
		c.For = nil
	case "vault":
		if c.Vault != nil {
			c.Vault.Command = ""
		}
	}
	return nil
}

func (k *conn) answer(c *Call, r Reply, err error) error {
	r.ID = c.ID
	if err != nil {
		r.Error = err.Error()
	}
	return k.send(r)
}

// slow does the calls that take a while: the others go on, and are answered before.
func (k *conn) slow(c *Call) bool {
	switch c.Do {
	case "earlier":
		go func() {
			var r Reply
			for _, i := range claude.SessionIndex(earlierMax) {
				r.Earlier = append(r.Earlier, Earlier{i.ID, i.Cwd, i.DisplayTitle(), i.Color, i.Time})
			}
			k.answer(c, r, nil)
		}()
	case "lists", "list", "list-page", "list-work", "list-do", "list-history":
		go func() {
			var r Reply
			err := k.listCall(c, &r)
			k.answer(c, r, err)
		}()
	case "folder", "move", "move-files", "move-read", "move-begin", "move-write", "move-in", "move-out", "move-undo":
		go func() {
			var r Reply
			err := k.s.moveCall(c, &r)
			k.answer(c, r, err)
		}()
	case "sharing":
		go func() { k.answer(c, Reply{Sharing: k.s.sharer.list()}, nil) }()
	case "share":
		go func() {
			p, err := k.s.sharer.do(c.Share)
			k.answer(c, Reply{Preview: p}, err)
		}()
	case "shared-list", "shared-own", "shared-get", "shared-put":
		go func() {
			r, err := k.s.sharedCall(k, c)
			k.answer(c, Reply{Shared: r}, err)
		}()
	case "vault": // it can be the main server's
		go func() { k.answer(c, Reply{}, k.s.vaultCall(c.Vault)) }()
	case "claude-update", "claude-renew":
		go func() {
			text, err := k.s.code.call(c)
			k.answer(c, Reply{Text: text}, err)
		}()
	case "mcp":
		go func() {
			if c.MCP == nil {
				k.answer(c, Reply{}, errors.New("No tool was named"))
				return
			}
			text, err := k.s.mcp(*c.MCP, "")
			k.answer(c, Reply{Text: text}, err)
		}()
	case "tree", "tree-new", "tree-ask", "tree-end":
		go func() {
			var r Reply
			err := k.s.treeCall(c, &r)
			k.answer(c, r, err)
		}()
	case "phone-app":
		go func() {
			a, err := phoneApp()
			k.answer(c, Reply{App: a}, err)
		}()
	case "phone-app-part":
		go func() {
			p, err := phoneAppData(c.Key, c.Past)
			k.answer(c, Reply{Part: p}, err)
		}()
	case "computers":
		go func() { k.answer(c, Reply{Computers: k.s.others.list(k.device)}, nil) }()
	case "add-computer":
		go func() {
			err := k.s.others.add(c.Text, c.use())
			k.answer(c, Reply{Computers: k.s.others.list(false)}, err)
		}()
	case "find-main":
		go func() {
			found, err := k.s.findMain(!c.Now)
			k.answer(c, Reply{Found: found}, err)
		}()
	case "join":
		go func() {
			code, err := k.s.join(c.Text)
			k.answer(c, Reply{Text: code}, err)
		}()
	case "join-wait":
		go func() { k.answer(c, Reply{}, k.s.joinWait()) }()
	case "join-done":
		go func() { k.answer(c, Reply{}, k.s.joinDone(c.Code)) }()
	case "claude-token":
		go func() {
			var err error
			if c.Text != "" {
				err = k.s.tokens.set(c.Key, c.Code, c.Text == "check")
			}
			k.answer(c, Reply{Tokens: k.s.tokens.list()}, err)
		}()
	case "computer-kind":
		go func() {
			err := k.s.others.setUse(c.Text, c.use())
			if err == nil && !c.use().Work {
				k.s.sharer.stop(c.Text)
			}
			k.answer(c, Reply{Computers: k.s.others.list(false)}, err)
		}()
	case "forget-computer":
		go func() {
			err := k.s.others.forget(c.Text)
			if err == nil {
				k.s.sharer.stop(c.Text)
			}
			k.answer(c, Reply{Computers: k.s.others.list(false)}, err)
		}()
	case "running":
		go func() { k.answer(c, Reply{Running: k.s.runs.read()}, nil) }()
	case "end":
		go func() {
			err := k.s.runs.end(c.Pid, c.Text, c.Now)
			k.answer(c, Reply{Stays: errors.Is(err, running.ErrStays)}, notStays(err))
		}()
	case "points", "query", "stop", "history", "row":
		h := k.s.find(c.Key)
		if h == nil {
			return false // do says so
		}
		if c.Do == "query" {
			h.query(c, func(data json.RawMessage, err error) { k.answer(c, Reply{Result: data}, err) })
			return true
		}
		if c.Do == "stop" {
			go func() {
				h.stop()
				k.answer(c, Reply{}, nil)
			}()
			return true
		}
		h.mu.Lock()
		id, from := h.s.ID, h.from
		h.mu.Unlock()
		if c.Do == "row" && c.Past == 0 {
			r, err := h.wholeRow(c.Epoch, c.Row)
			k.answer(c, Reply{Past: &Past{Rows: []*Row{r}}}, err)
			return true
		}
		if c.Do != "points" {
			go func() {
				hist := claude.ReadEarlier(from, c.Past)
				rows := historyRows(hist)
				if c.Do == "row" {
					if c.Row < 0 || c.Row >= len(rows) {
						k.answer(c, Reply{}, errNoRow)
						return
					}
					rows, hist.Past = rows[c.Row:c.Row+1], 0
				} else if c.Light {
					rows = liteRows(rows)
				}
				k.answer(c, Reply{Past: &Past{rows, hist.Past}}, nil)
			}()
			return true
		}
		go func() {
			var r Reply
			for _, p := range claude.Points(id) {
				r.Points = append(r.Points, Point{p.ID, p.Before, p.Text, p.Time})
			}
			k.answer(c, r, nil)
		}()
	default:
		return false
	}
	return true
}

func (k *conn) do(c *Call, r *Reply) (err error) {
	switch c.Do {
	case "follow":
		if k.follows == nil {
			k.follows = make(chan struct{})
			go k.s.follow(k.follows, func(o *Overview) error { return k.send(Reply{Overview: o}) })
		}
		return nil
	case "spaces":
		if k.spaces == nil {
			k.spaces = make(chan struct{})
			go k.s.spaces.follow(k.spaces, func(w *Workspace) error { return k.send(Reply{Spaces: w}) })
		}
		return nil
	case "notices":
		if k.notices == nil {
			k.notices = make(chan struct{})
			if !k.device {
				k.s.shows.Add(1)
			}
			go k.s.notices.follow(k.notices, func(n Notices) error { return k.send(Reply{Notices: &n}) })
		}
		return nil
	case "claude":
		if k.code == nil {
			k.code = make(chan struct{})
			go k.s.code.follow(k.code, func(a ClaudeCodes) error { return k.send(Reply{Claude: &a}) })
		}
		return nil
	case "with-app":
		if len(AppCommand) > 0 { // not terminus-server, which is there without an app
			k.s.withApp.set(k, c.Now)
		}
		return nil
	case "notice-shown":
		k.s.notices.shown(c.Text)
		return nil
	case "notice-history":
		r.Told = k.s.notices.history()
		return nil
	case "notice-seen": // Text: its ID; "": all
		k.s.notices.dismissed(c.Text)
		return nil
	case "space-put", "space-drop", "space-defaults":
		return k.spaceCall(c, r)
	case "open":
		r.Key, err = k.s.open(c.Open)
		return err
	case "retire":
		return k.s.retire(c.Now)
	case "network":
		if c.Text != "" {
			err = k.s.net.turn(c.Text == "on")
		}
		r.Network = k.s.net.state()
		return err
	case "allow-check":
		return k.s.lists.allowForeign(c.Key, c.Text)
	case "own-main":
		return k.s.net.stayOwn(c.Now)
	case "join-stop":
		k.s.unjoin()
		return nil
	case "joins":
		r.Joins = k.s.joins.list()
		return nil
	case "join-allow":
		r.Text, err = k.s.joins.decide(c.Text, c.Code, c.Now, c.use())
		return err
	case "pair":
		r.Link, err = k.s.net.link()
		return err
	case "unpair":
		err = k.s.net.remove(c.Text)
		r.Network = k.s.net.state()
		return err
	case "unwatch":
		k.unwatch(c.Key)
		return nil
	case "unlist":
		k.leaveList(c.Key)
		return nil
	case "ping": // is the connection still there?
		return nil
	case "leave": // a device forgets this computer
		if k.device {
			return k.s.net.leave(k)
		}
		return nil
	case "list-main": // it says that it has the to-do list
		return k.s.main.claim(k, c.Text, c.Work)
	case "mcp-told":
		if c.Told != nil {
			k.s.main.told(k, c.Told)
		}
		return nil
	case "main-login":
		return k.s.main.takeLogin(k, c.Code)
	case "main-vaults":
		return k.s.main.takeVaults(k, c.Vaults)
	case "icon":
		k.s.icons.retry()
	case "present":
		k.s.present(k, c.Now)
		k.s.notices.look(k, c.Text)
		return nil
	case "keys":
		if c.Keys != nil {
			newer, err := k.s.others.keys.take(*c.Keys)
			if err != nil {
				return err
			}
			if newer || !k.device { // the app here has kept them already
				k.s.others.spreadKeys()
			}
		}
		now := k.s.others.keys.read()
		r.Keys = &now
		return nil
	case "computer":
		name, _ := os.Hostname()
		name, _, _ = strings.Cut(name, ".")
		r.Computer = &Computer{Name: name, Home: claude.Home, Accounts: claude.Accounts()}
		return nil
	}
	h := k.s.find(c.Key)
	if h == nil {
		return errors.New("The session is not open")
	}
	switch c.Do {
	case "watch":
		k.unwatch(c.Key)
		stop := make(chan struct{})
		k.watched[c.Key] = stop
		go h.Watch(c.Epoch, c.Seq, c.Light, stop, func(data json.RawMessage) error {
			err := k.send(Reply{Update: data})
			if err != nil {
				k.c.Close() // it connects again, and says what it has
			}
			return err
		})
		return nil
	case "close":
		k.s.closeSession(h)
		id, _ := h.now.Load().(string)
		k.s.notices.set("session/"+id, nil)
		return nil
	}
	h.usedBy(c, cmp.Or(c.From, k.name()))
	return h.do(c)
}

func (k *conn) unwatch(key string) {
	if stop := k.watched[key]; stop != nil {
		close(stop)
		delete(k.watched, key)
	}
}

func (k *conn) send(r Reply) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.c.SetWriteDeadline(time.Now().Add(writeTime))
	_, err = k.c.Write(append(data, '\n'))
	return err
}
