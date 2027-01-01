package vault

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"terminus/internal/claude"
)

// Patience is how long a request waits for the user.
const Patience = 2 * time.Minute

// Server has the aws-vault commands, and the address where sessions ask for credentials.
type Server struct {
	dir     string
	changed func()
	token   string
	addr    string
	listen  net.Listener

	mu     sync.Mutex
	vaults map[string]*Vault // by command
	byPath map[string]*Vault
	lent   map[string]*lent // by path
	here   bool

	used func(id string) bool // see AskOnlyIf; nil: all are
}

// address is where sessions ask, and what they show for it.
type address struct{ Addr, Token string }

// listen takes the address of last time: sessions that outlive the app know no other one.
func listen(file string) (net.Listener, address, error) {
	var at address
	if claude.ReadJSON(file, &at) && at.Token != "" && strings.HasPrefix(at.Addr, "127.0.0.1:") {
		if l, err := net.Listen("tcp", at.Addr); err == nil {
			return l, at, nil
		}
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, at, err
	}
	at = address{l.Addr().String(), rand.Text()}
	data, err := json.Marshal(at)
	if err == nil {
		err = claude.WriteFile(file, data, 0o600)
	}
	if err != nil {
		slog.Warn("sessions that outlive the app will lose AWS", "error", err)
	}
	return l, at, nil
}

// NewServer keeps a log in dir. changed is called from any goroutine.
func NewServer(dir string, changed func()) (*Server, error) {
	l, at, err := listen(filepath.Join(dir, "aws-address.json"))
	if err != nil {
		return nil, err
	}
	s := &Server{dir: dir, changed: changed, token: at.Token, addr: at.Addr, listen: l,
		vaults: map[string]*Vault{}, byPath: map[string]*Vault{}}
	go http.Serve(l, s)
	return s, nil
}

// Vault is the one for a command, nil if that isn't one. Sessions of all projects share it.
func (s *Server) Vault(text string) *Vault {
	text = strings.TrimSpace(text)
	s.mu.Lock()
	defer s.mu.Unlock()
	if v := s.vaults[text]; v != nil {
		return v
	}
	c, ok := Parse(text)
	if !ok {
		return nil
	}
	v := newVault(c, s.dir, s.changed)
	v.present = s.here
	s.vaults[text] = v
	s.byPath["/"+ID(text)] = v
	return v
}

// ID names a command: the same after a restart, and it doesn't give the command away.
func ID(text string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.TrimSpace(text))))[:16]
}

// ByID is one that Vault made before, or nil.
func (s *Server) ByID(id string) *Vault {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.byPath["/"+id]
}

// All are the ones there are, by ID.
func (s *Server) All() map[string]*Vault {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]*Vault{}
	for path, v := range s.byPath {
		out[path[1:]] = v
	}
	return out
}

// Env is for the sessions that use it.
func (s *Server) Env(v *Vault) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for path, o := range s.byPath {
		if o == v {
			return s.env(v.cmd.tabEnv(), path)
		}
	}
	return nil
}

func (s *Server) env(tab []string, path string) []string {
	return append(slices.Clone(tab), "AWS_CONTAINER_CREDENTIALS_FULL_URI=http://"+s.addr+path, "AWS_CONTAINER_AUTHORIZATION_TOKEN="+s.token)
}

// AskOnlyIf says whether a session uses the one with an ID, here or on another computer. What a
// closed session left running gets the credentials there are, but the user isn't asked for it.
func (s *Server) AskOnlyIf(used func(id string) bool) {
	s.mu.Lock()
	s.used = used
	s.mu.Unlock()
}

// SetPresent says whether the user is at the app.
func (s *Server) SetPresent(on bool) {
	s.mu.Lock()
	s.here = on
	var all []*Vault
	for _, v := range s.vaults {
		all = append(all, v)
	}
	s.mu.Unlock()
	for _, v := range all {
		v.SetPresent(on)
	}
}

func (s *Server) Stop() {
	s.listen.Close() // for the next start to have the address
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, v := range s.vaults {
		v.Stop()
	}
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	reply := func(code int, body any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(body)
	}
	if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte(s.token)) != 1 {
		reply(http.StatusForbidden, map[string]string{"message": "wrong token"})
		return
	}
	s.mu.Lock()
	get := (func(context.Context) (*Credentials, error))(nil)
	var has func() *Credentials
	if l := s.lent[r.URL.Path]; l != nil {
		get, has = l.get, l.has
	} else if v := s.byPath[r.URL.Path]; v != nil {
		get, has = v.Get, v.has
	}
	used := s.used
	s.mu.Unlock()
	if get != nil && used != nil && !used(strings.TrimPrefix(r.URL.Path, "/")) {
		get = func(context.Context) (*Credentials, error) {
			if c := has(); c.left() > 0 {
				return c, nil
			}
			return nil, errUnused
		}
	}
	if get == nil || r.Method != http.MethodGet {
		reply(http.StatusNotFound, map[string]string{"message": "nothing here"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), Patience)
	defer cancel()
	c, err := get(ctx)
	if err != nil {
		reply(http.StatusServiceUnavailable, map[string]string{"code": "Locked", "message": err.Error()})
		return
	}
	reply(http.StatusOK, map[string]string{"AccessKeyId": c.AccessKeyId, "SecretAccessKey": c.SecretAccessKey,
		"Token": c.SessionToken, "Expiration": c.Expiration.UTC().Format(time.RFC3339)})
}
