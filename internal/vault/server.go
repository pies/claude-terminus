package vault

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const patience = 2 * time.Minute // a request waits this long for the user

// Server has the app's aws-vault commands, and the address where sessions ask for credentials.
type Server struct {
	dir     string
	changed func()
	token   string
	addr    string

	mu     sync.Mutex
	vaults map[string]*Vault // by command
	byPath map[string]*Vault
	here   bool
}

// NewServer keeps a log in dir. changed is called from any goroutine.
func NewServer(dir string, changed func()) (*Server, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s := &Server{dir: dir, changed: changed, token: rand.Text(), addr: l.Addr().String(),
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
	s.byPath[fmt.Sprintf("/%d", len(s.byPath)+1)] = v
	return v
}

// Env is for the sessions that use it.
func (s *Server) Env(v *Vault) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for path, o := range s.byPath {
		if o == v {
			return append(v.cmd.tabEnv(), "AWS_CONTAINER_CREDENTIALS_FULL_URI=http://"+s.addr+path, "AWS_CONTAINER_AUTHORIZATION_TOKEN="+s.token)
		}
	}
	return nil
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
	v := s.byPath[r.URL.Path]
	s.mu.Unlock()
	if v == nil || r.Method != http.MethodGet {
		reply(http.StatusNotFound, map[string]string{"message": "nothing here"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), patience)
	defer cancel()
	c, err := v.get(ctx)
	if err != nil {
		reply(http.StatusServiceUnavailable, map[string]string{"code": "Locked", "message": err.Error()})
		return
	}
	reply(http.StatusOK, map[string]string{"AccessKeyId": c.AccessKeyId, "SecretAccessKey": c.SecretAccessKey,
		"Token": c.SessionToken, "Expiration": c.Expiration.UTC().Format(time.RFC3339)})
}
