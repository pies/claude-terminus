package server

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"time"

	"claude-terminus/internal/claude"
)

// Server has the open sessions of this computer.
type Server struct {
	start    Start
	mu       sync.Mutex
	sessions []*Session
	closed   bool
}

func New() *Server { return &Server{start: startClaude} }

// Socket is where the apps on this computer find the server.
func Socket() string { return filepath.Join(claude.StateHome(), "claude-terminus", "server.sock") }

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
	s.mu.Lock()
	all := s.sessions
	s.sessions, s.closed = nil, true
	s.mu.Unlock()
	var waits []func()
	for _, h := range all {
		waits = append(waits, h.close())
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

// open opens a session, or finds it open.
func (s *Server) open(o *Open) error {
	if o == nil || !sessionID.MatchString(o.ID) { // it becomes part of a path
		return errors.New("Not a session's ID")
	}
	if !filepath.IsAbs(o.Cwd) || !claude.IsDir(o.Cwd) {
		return fmt.Errorf("There is no folder %s", o.Cwd)
	}
	if o.Account != "" && !slices.Contains(claude.Accounts(), o.Account) {
		return fmt.Errorf("There is no account %q", o.Account)
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return errors.New("The server is stopping")
	}
	for _, h := range s.sessions {
		if h.key == o.ID {
			s.mu.Unlock()
			return nil
		}
	}
	h := newSession(*o, s.start)
	h.mu.Lock() // a prompt waits until what came earlier is there
	s.sessions = append(s.sessions, h)
	s.mu.Unlock()
	defer h.mu.Unlock()
	if o.Resume {
		h.load(claude.ReadHistory(o.ID, ""))
	}
	return nil
}

func (s *Server) closeSession(h *Session) {
	s.mu.Lock()
	s.sessions = slices.DeleteFunc(s.sessions, func(o *Session) bool { return o == h })
	s.mu.Unlock()
	h.close()
}

// States are the open sessions.
func (s *Server) States() []*State {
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
	maxCall   = 64 << 20         // a prompt with pictures
	writeTime = 30 * time.Second // a client that takes nothing for so long is gone
)

type conn struct {
	s  *Server
	c  net.Conn
	mu sync.Mutex // one line at a time
	// watched has, for each session the client watches, what ends that.
	watched map[string]chan struct{}
}

func (s *Server) serve(c net.Conn) {
	k := &conn{s: s, c: c, watched: map[string]chan struct{}{}}
	defer func() {
		for _, stop := range k.watched {
			close(stop)
		}
		c.Close()
	}()
	lines := bufio.NewScanner(c)
	lines.Buffer(make([]byte, 0, 64<<10), maxCall)
	greeted := false
	for lines.Scan() {
		var call Call
		if json.Unmarshal(lines.Bytes(), &call) != nil {
			return // not one of our clients
		}
		if !greeted {
			if call.Do != "hello" || call.Protocol != Protocol {
				k.send(Reply{ID: call.ID, Protocol: Protocol, Error: "This app and the server have different versions: update both"})
				return
			}
			greeted = true
			k.send(Reply{ID: call.ID, Protocol: Protocol})
			continue
		}
		reply := Reply{ID: call.ID}
		if err := k.do(&call, &reply); err != nil {
			reply.Error = err.Error()
		}
		if k.send(reply) != nil {
			return
		}
	}
}

func (k *conn) do(c *Call, r *Reply) error {
	switch c.Do {
	case "sessions":
		r.Sessions = k.s.States()
		return nil
	case "open":
		return k.s.open(c.Open)
	case "unwatch":
		k.unwatch(c.Key)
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
		go h.Watch(c.Epoch, c.Seq, stop, func(data json.RawMessage) error {
			err := k.send(Reply{Update: data})
			if err != nil {
				k.c.Close() // it connects again, and says what it has
			}
			return err
		})
		return nil
	case "close":
		k.s.closeSession(h)
		return nil
	}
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
