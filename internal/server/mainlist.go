package server

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"terminus/internal/claude"
	"terminus/internal/todo"
	"terminus/internal/vault"
)

// There is one to-do list, on the main server: the one that the other computers were added to. It
// keeps a connection to each of them and says there that it has the list. From then on, those keep
// none: they only give their sessions the Terminus MCP, whose calls go to the main server by that
// connection.
//
//	claude → terminus-server mcp → the server there → (Reply.Ask) the main server → (Call.Told) back

// MCPCall is a call of one of the Terminus MCP's tools, or what a server wants of the main one's AWS
// Vault (sharedvault.go).
type MCPCall struct {
	N       int64             `json:"n,omitempty"` // between two servers: the answer has it
	List    string            `json:"list,omitempty"`
	Session string            `json:"session,omitempty"`
	Tool    string            `json:"tool,omitempty"` // "": its instructions
	Args    map[string]string `json:"args,omitempty"`
	Vault   *VaultCall        `json:"vault,omitempty"`
}

// MCPTold is what came of it.
type MCPTold struct {
	N     int64              `json:"n"`
	Text  string             `json:"text,omitempty"`
	Error string             `json:"error,omitempty"`
	AWS   *vault.Credentials `json:"aws,omitempty"`
}

const (
	mainWait   = 20 * time.Second // for the main server's answer
	claimAgain = 5 * time.Minute  // when a computer said no
	findAgain  = 15 * time.Second // when it could not be reached
)

// mainServer is the one that has the list, if that isn't this one.
type mainServer struct {
	s         *Server
	file      string
	vaultFile string

	mu      sync.Mutex
	saved   savedMain
	k       *conn // nil: it isn't connected now
	n       int64
	waiting map[int64]chan *MCPTold
	login   string        // to Claude, a token that the main server lends; it isn't kept in a file
	vaults  *SharedVaults // nil: it lends none. It is replaced, never changed

	saying sync.Mutex
	saidTo *conn // who knows whether somebody is here
	said   bool
}

type savedMain struct {
	Device string `json:"device"` // its pairing here
	Name   string `json:"name"`
	Work   bool   `json:"work"` // Remote.Work: it keeps the list, and gives AWS Vault; else it only uses the sessions here
}

func mainFile() string {
	return filepath.Join(claude.StateHome(), "terminus", "main-server.json")
}

func newMainServer(s *Server) *mainServer {
	m := &mainServer{s: s, file: mainFile(), vaultFile: sharedVaultFile(), waiting: map[int64]chan *MCPTold{}}
	claude.ReadJSON(m.file, &m.saved)
	m.readVaults()
	return m
}

// ListKeeper is the name of the computer that keeps the to-do list; "": this one does.
func ListKeeper() string {
	if name, work := savedMainServer(); work {
		return name
	}
	return ""
}

func savedMainServer() (name string, work bool) {
	var m savedMain
	claude.ReadJSON(mainFile(), &m)
	if !slices.ContainsFunc(SavedNetwork().Devices, func(d Device) bool { return d.ID == m.Device }) {
		return "", false
	}
	return m.Name, m.Work
}

// OnlyRunsFor is the name of the main server for which this computer only runs Claude; "": none.
func OnlyRunsFor() string {
	if name, work := savedMainServer(); !work {
		return name
	}
	return ""
}

// name is ListKeeper for the server itself.
func (m *mainServer) name() string {
	if name, work := m.any(); work {
		return name
	}
	return ""
}

// onlyRuns is OnlyRunsFor.
func (m *mainServer) onlyRuns() bool {
	name, work := m.any()
	return name != "" && !work
}

// any is the main server, whatever this computer is for.
func (m *mainServer) any() (name string, work bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.saved.Device == "" || !m.s.net.has(m.saved.Device) { // removed since
		return "", false
	}
	return m.saved.Name, m.saved.Work
}

// claim: the server at the other end of k is the main one, and has the list if this computer is for work.
func (m *mainServer) claim(k *conn, name string, work bool) error {
	device := m.s.net.deviceOf(k)
	if device == "" {
		return errors.New("Only a paired server can keep the to-do list")
	}
	now, _ := m.any()
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case now != "" && m.saved.Device != device:
		return fmt.Errorf("%s keeps the to-do list", now)
	case now == "" && len(m.s.others.direct()) > 0:
		return errors.New("This is a main server itself: other computers were added to it")
	}
	if want := (savedMain{device, deviceName(name), work}); m.saved != want {
		if err := writeJSON(m.file, want); err != nil {
			return err
		}
		if want.Device != m.saved.Device {
			m.login = ""
		}
		if want.Device != m.saved.Device || !work { // another one's, or none any more
			m.vaults = nil
			os.Remove(m.vaultFile)
		}
		m.saved = want
		slog.Info("the to-do list is on the main server", "name", want.Name)
	}
	m.k = k
	if work {
		go m.s.lists.leave()
	}
	return nil
}

func (m *mainServer) gone(k *conn) {
	m.mu.Lock()
	if m.k != k {
		m.mu.Unlock()
		return
	}
	m.k = nil
	for n, w := range m.waiting {
		delete(m.waiting, n)
		close(w)
	}
	m.away()
	m.mu.Unlock()
	m.s.changed()
}

// ask has the main server do a call of the Terminus MCP.
func (m *mainServer) ask(name string, c MCPCall) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), mainWait)
	defer cancel()
	told, err := m.send(ctx, c)
	switch {
	case errors.Is(err, errMainAway):
		return "", fmt.Errorf("The to-do list is on %s, which is not connected now. Try again later", name)
	case errors.Is(err, errMainLost):
		return "", fmt.Errorf("The connection to %s was lost: it may have been done or not", name)
	case errors.Is(err, context.DeadlineExceeded):
		return "", fmt.Errorf("%s gave no answer: it may have been done or not", name)
	case err != nil:
		return "", err
	case told.Error != "":
		return "", errors.New(told.Error)
	}
	return told.Text, nil
}

var (
	errMainAway = errors.New("it is not connected now")
	errMainLost = errors.New("the connection was lost")
)

// send asks the main server, and waits for what it tells.
func (m *mainServer) send(ctx context.Context, c MCPCall) (*MCPTold, error) {
	w := make(chan *MCPTold, 1)
	m.mu.Lock()
	k := m.k
	if k == nil {
		m.mu.Unlock()
		return nil, errMainAway
	}
	m.n++
	c.N = m.n
	m.waiting[c.N] = w
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.waiting, c.N)
		m.mu.Unlock()
	}()
	if err := k.send(Reply{Ask: &c}); err != nil {
		return nil, errMainLost
	}
	select {
	case told := <-w:
		if told == nil {
			return nil, errMainLost
		}
		return told, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (m *mainServer) told(k *conn, t *MCPTold) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if w := m.waiting[t.N]; w != nil && m.k == k {
		delete(m.waiting, t.N)
		w <- t
	}
}

// mcp does a call of the Terminus MCP, on the list wherever it is. from is the computer that it is
// from, if what that one writes needs leave before Claude acts on it here.
func (s *Server) mcp(c MCPCall, from string) (string, error) {
	if c.Tool == askTool {
		if from != "" {
			return "", errors.New("That is for the sessions of this computer")
		}
		if strings.TrimSpace(c.Args["summary"]) == "" {
			return "", errors.New("The main session was not asked yet. Call this again with a summary: what was done and why, what was tested, and what to look out for")
		}
		return s.askMerge(c.Session, c.Args["summary"])
	}
	if name := s.main.name(); name != "" {
		return s.main.ask(name, c)
	}
	target := ""
	if l := s.lists.find(c.List); l != nil {
		target = l.target()
	}
	return todo.CallTool(target, c.Session, from, c.Tool, c.Args)
}

// mcpHere is the --mcp-config of a session whose calls go through this server.
func (s *Server) mcpHere(list, session string) string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return todo.MCPThrough(exe, Socket(), list, session)
}

// AskMCP is for the program that claude starts (todo.MCP): it asks the server on this computer.
func AskMCP(socket, list, session, tool string, args map[string]string) (string, error) {
	c, err := net.Dial("unix", cmp.Or(socket, Socket()))
	if err != nil {
		return "", errors.New("the Terminus server doesn't run")
	}
	k, err := Connect(c, func(*Update, *Overview) {}, func() {})
	if err != nil {
		return "", err
	}
	defer k.Close()
	r, err := k.Call(Call{Do: "mcp", MCP: &MCPCall{List: list, Session: session, Tool: tool, Args: args}})
	if err != nil {
		return "", err
	}
	return r.Text, nil
}

// --- the main server's side -----------------------------------------------------------------

// serveLists keeps a connection to each computer that was added here, for its sessions' calls.
func (s *Server) serveLists(every time.Duration, done <-chan struct{}) {
	held := map[string]*holding{}
	tick := time.NewTicker(every)
	defer tick.Stop()
	lent, login := false, ""
	for {
		if now := s.main.lent() != nil; now != lent { // the main server forgot this one
			lent = now
			s.borrow()
		}
		if now := s.main.lentLogin(); now != login { // the same
			login = now
			s.loginMoved()
		}
		wanted := map[string]bool{}
		if s.main.name() == "" {
			if s.lists != nil && !appState(&struct{}{}) && len(s.lists.each()) == 0 { // the main server forgot this one
				s.lists.open(ListFor{})
			}
			for _, c := range s.others.direct() {
				wanted[c.ID] = true
				h := held[c.ID]
				if h != nil && h.kind != s.kindOf(c) { // connects again, as the other
					h.end()
					h = nil
				}
				if h == nil {
					h = &holding{kind: s.kindOf(c)}
					held[c.ID] = h
				}
				if r := s.others.find(c.ID); r != nil && h.start() {
					go h.hold(s, *r, every)
				}
			}
		}
		for id, h := range held {
			if !wanted[id] {
				h.end()
				delete(held, id)
			}
		}
		select {
		case <-tick.C:
		case <-done:
			for _, h := range held {
				h.end()
			}
			return
		}
	}
}

// kind is what a connection was made for.
type kind struct {
	Use
	token string // of the login that is lent
}

func (s *Server) kindOf(c Known) kind {
	k := kind{Use: c.Use}
	if c.Lends {
		k.token = s.tokens.of(c.Account)
	}
	return k
}

type holding struct {
	kind  kind
	mu    sync.Mutex
	k     *Client
	busy  bool
	ended bool
	next  time.Time
}

func (h *holding) start() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.busy || h.ended || time.Now().Before(h.next) {
		return false
	}
	h.busy = true
	return true
}

func (h *holding) rest(d time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.k, h.busy = nil, false
	if next := time.Now().Add(d); next.After(h.next) { // one that said no is also lost, right after
		h.next = next
	}
}

func (h *holding) end() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.ended = true
	if h.k != nil {
		h.k.Close()
	}
}

func (h *holding) hold(s *Server, r Remote, every time.Duration) {
	ready, lost := make(chan struct{}), make(chan struct{})
	var k *Client
	k, err := r.Connect(func(u *Update, _ *Overview) {
		if u != nil && u.Notices != nil {
			s.notices.from(h, r.Name, u.Notices)
			return
		}
		if u != nil && u.Claude != nil {
			<-ready
			s.code.from(h, k, r.Name, u.Claude)
			return
		}
		if u == nil || u.Ask == nil {
			return
		}
		go func() {
			<-ready
			told := &MCPTold{N: u.Ask.N}
			var err error
			from := r.Name
			if r.Trust {
				from = ""
			}
			if now := s.others.find(r.Fingerprint); now == nil || !r.Work || !now.Work {
				told.Error = "The main server gives this computer nothing: it is a Mini Host"
			} else if u.Ask.Vault != nil {
				told.AWS, err = s.askedVault(h, r.Name, u.Ask.Vault)
				if err != nil {
					told.Error = err.Error()
				}
				select {
				case <-lost: // it was the last word of a computer that is gone
					s.presentFrom(h, false)
				default:
				}
			} else if told.Text, err = s.mcp(*u.Ask, from); err != nil {
				told.Error = err.Error()
			}
			k.Call(Call{Do: "mcp-told", Told: told})
		}()
	}, func() {
		close(lost)
		h.rest(0)
		s.presentFrom(h, false)
		s.notices.from(h, r.Name, nil)
		s.code.from(h, nil, "", nil)
	})
	if err != nil {
		h.rest(findAgain)
		return
	}
	close(ready)
	h.mu.Lock()
	h.k = k
	ended := h.ended
	h.mu.Unlock()
	if ended {
		k.Close()
		return
	}
	if _, err := k.Call(Call{Do: "list-main", Text: hostName(), Work: r.Work}); err != nil {
		slog.Warn("a computer doesn't take its to-do list from here", "name", r.Name, "error", err)
		h.rest(claimAgain)
		k.Close()
		return
	}
	if _, err := k.Call(Call{Do: "main-login", Code: h.kind.token}); err != nil && h.kind.token != "" {
		slog.Warn("a computer doesn't take the Claude login", "name", r.Name, "error", err)
	}
	if k.Notices {
		if _, err := k.Call(Call{Do: "notices"}); err != nil {
			slog.Warn("no notices from a computer", "name", r.Name, "error", err)
		}
	}
	if k.Updates {
		if _, err := k.Call(Call{Do: "claude"}); err != nil {
			slog.Warn("no news of Claude Code from a computer", "name", r.Name, "error", err)
		}
	}
	if !r.Work {
		return
	}
	go s.sharer.hold(k, r.Fingerprint, 5*every, lost)
	s.shareVaults(k, every, lost)
}

// --- the lists of a computer that keeps none ---------------------------------------------------

// leave ends the lists here: the main server has one. What was in them stays in their files.
func (ls *lists) leave() {
	if ls == nil {
		return
	}
	for _, l := range ls.each() {
		l.ask(func() {
			for w := range l.watchers {
				w.k.c.Close() // it connects again, and is told where the list is
			}
		})
		ls.drop(l)
	}
}
