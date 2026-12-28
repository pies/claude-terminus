package server

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/todo"
)

// There is one to-do list, on the main server: the one that the other computers were added to. It
// keeps a connection to each of them and says there that it has the list. From then on, those keep
// none: they only give their sessions the Terminus MCP, whose calls go to the main server by that
// connection.
//
//	claude → terminus-server mcp → the server there → (Reply.Ask) the main server → (Call.Told) back

// MCPCall is a call of one of the Terminus MCP's tools.
type MCPCall struct {
	N       int64             `json:"n,omitempty"` // between two servers: the answer has it
	List    string            `json:"list,omitempty"`
	Session string            `json:"session,omitempty"`
	Tool    string            `json:"tool,omitempty"` // "": its instructions
	Args    map[string]string `json:"args,omitempty"`
}

// MCPTold is what came of it.
type MCPTold struct {
	N     int64  `json:"n"`
	Text  string `json:"text,omitempty"`
	Error string `json:"error,omitempty"`
}

const (
	mainWait   = 20 * time.Second // for the main server's answer
	claimAgain = 5 * time.Minute  // when a computer said no
	findAgain  = 15 * time.Second // when it could not be reached
)

// mainServer is the one that has the list, if that isn't this one.
type mainServer struct {
	s    *Server
	file string

	mu      sync.Mutex
	saved   savedMain
	k       *conn // nil: it isn't connected now
	n       int64
	waiting map[int64]chan *MCPTold
}

type savedMain struct {
	Device string `json:"device"` // its pairing here
	Name   string `json:"name"`
}

func mainFile() string {
	return filepath.Join(claude.StateHome(), "claude-terminus", "main-server.json")
}

func newMainServer(s *Server) *mainServer {
	m := &mainServer{s: s, file: mainFile(), waiting: map[int64]chan *MCPTold{}}
	claude.ReadJSON(m.file, &m.saved)
	return m
}

// ListKeeper is the name of the computer that keeps the to-do list; "": this one does.
func ListKeeper() string {
	var m savedMain
	claude.ReadJSON(mainFile(), &m)
	if !slices.ContainsFunc(SavedNetwork().Devices, func(d Device) bool { return d.ID == m.Device }) {
		return ""
	}
	return m.Name
}

// name is ListKeeper for the server itself.
func (m *mainServer) name() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.saved.Device == "" || !m.s.net.has(m.saved.Device) { // removed since
		return ""
	}
	return m.saved.Name
}

// claim: the server at the other end of k has the list.
func (m *mainServer) claim(k *conn, name string) error {
	device := m.s.net.deviceOf(k)
	if device == "" {
		return errors.New("Only a paired server can keep the to-do list")
	}
	now := m.name()
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case now != "" && m.saved.Device != device:
		return fmt.Errorf("%s keeps the to-do list", now)
	case now == "" && len(m.s.others.direct()) > 0:
		return errors.New("This is a main server itself: other computers were added to it")
	}
	if want := (savedMain{device, deviceName(name)}); m.saved != want {
		if err := writeJSON(m.file, want); err != nil {
			return err
		}
		m.saved = want
		slog.Info("the to-do list is on the main server", "name", want.Name)
	}
	m.k = k
	go m.s.lists.leave()
	return nil
}

func (m *mainServer) gone(k *conn) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.k == k {
		m.k = nil
		for n, w := range m.waiting {
			delete(m.waiting, n)
			close(w)
		}
	}
}

// ask has the main server do it.
func (m *mainServer) ask(name string, c MCPCall) (string, error) {
	w := make(chan *MCPTold, 1)
	m.mu.Lock()
	k := m.k
	if k == nil {
		m.mu.Unlock()
		return "", fmt.Errorf("The to-do list is on %s, which is not connected now. Try again later", name)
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
		return "", err
	}
	select {
	case told := <-w:
		if told == nil {
			return "", fmt.Errorf("The connection to %s was lost: it may have been done or not", name)
		}
		if told.Error != "" {
			return "", errors.New(told.Error)
		}
		return told.Text, nil
	case <-time.After(mainWait):
		return "", fmt.Errorf("%s gave no answer: it may have been done or not", name)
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

// mcp does a call of the Terminus MCP, on the list wherever it is.
func (s *Server) mcp(c MCPCall) (string, error) {
	if name := s.main.name(); name != "" {
		return s.main.ask(name, c)
	}
	target := ""
	if l := s.lists.find(c.List); l != nil {
		target = l.target()
	}
	return todo.CallTool(target, c.Session, c.Tool, c.Args)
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
	c, err := net.Dial("unix", socket)
	if err != nil {
		return "", errors.New("the Claude Terminus server doesn't run")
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
	for {
		wanted := map[string]bool{}
		if s.main.name() == "" {
			if s.lists != nil && !appState(&struct{}{}) && len(s.lists.each()) == 0 { // the main server forgot this one
				s.lists.open(ListFor{})
			}
			for _, c := range s.others.direct() {
				wanted[c.ID] = true
				h := held[c.ID]
				if h == nil {
					h = &holding{}
					held[c.ID] = h
				}
				if r := s.others.find(c.ID); r != nil && h.start() {
					go h.hold(s, *r)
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

type holding struct {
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

func (h *holding) hold(s *Server, r Remote) {
	ready := make(chan struct{})
	var k *Client
	k, err := r.Connect(func(u *Update, _ *Overview) {
		if u == nil || u.Ask == nil {
			return
		}
		go func() {
			<-ready
			told := &MCPTold{N: u.Ask.N}
			var err error
			if told.Text, err = s.mcp(*u.Ask); err != nil {
				told.Error = err.Error()
			}
			k.Call(Call{Do: "mcp-told", Told: told})
		}()
	}, func() { h.rest(0) })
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
	if _, err := k.Call(Call{Do: "list-main", Text: hostName()}); err != nil {
		slog.Warn("a computer doesn't take its to-do list from here", "name", r.Name, "error", err)
		h.rest(claimAgain)
		k.Close()
	}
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
