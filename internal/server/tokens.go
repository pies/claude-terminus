package server

import (
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"claude-terminus/internal/claude"
)

// Claude logins for other computers, so that the user needn't log in on each. What the main server
// lends is a token of its own, that the user made for this with "claude setup-token": it is good for a
// year, and for Claude only. Never the login itself (.credentials.json): that one could be renewed
// there, which ends it here, and the file has the logins of MCP servers too.
//
// The token goes to the computers that the user chose, by the connection to them, whenever that is
// made. They keep it in memory, and give it to claude in its environment.

// Token says that there is one.
type Token struct {
	Account string    `json:"account"` // "": the main one
	Made    time.Time `json:"made"`
}

const tokenLasts = 365 * 24 * time.Hour

func (t Token) Ends() time.Time { return t.Made.Add(tokenLasts) }

type savedToken struct {
	Token
	Secret string `json:"secret"`
}

type tokens struct {
	file  string
	check func(token string) error

	mu  sync.Mutex
	all []savedToken
}

func newTokens() *tokens {
	t := &tokens{file: filepath.Join(claude.StateHome(), "claude-terminus", "claude-tokens.json"), check: claude.CheckToken}
	claude.ReadJSON(t.file, &t.all)
	return t
}

func (t *tokens) list() []Token {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := []Token{}
	for _, s := range t.all {
		out = append(out, s.Token)
	}
	return out
}

func (t *tokens) of(account string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, s := range t.all {
		if s.Account == account {
			return s.Secret
		}
	}
	return ""
}

var tokenLike = regexp.MustCompile(`^sk-ant-oat[A-Za-z0-9_-]{20,}$`)

// set keeps an account's token, once Claude has answered with it; "" forgets it.
func (t *tokens) set(account, secret string, keep bool) error {
	secret = strings.Join(strings.Fields(secret), "") // a terminal breaks it into lines
	if keep {
		if !tokenLike.MatchString(secret) {
			return errors.New("This is not a token of “claude setup-token”: those start with sk-ant-oat")
		}
		if account != "" && !slices.Contains(claude.Accounts(), account) {
			return errors.New("There is no such account")
		}
		if err := t.check(secret); err != nil {
			return err
		}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	was := t.all
	t.all = slices.DeleteFunc(slices.Clone(t.all), func(s savedToken) bool { return s.Account == account })
	if keep {
		t.all = append(t.all, savedToken{Token{account, time.Now()}, secret})
	}
	if err := writeJSON(t.file, t.all); err != nil {
		t.all = was
		return err
	}
	return nil
}

// --- on the others -----------------------------------------------------------------------------

// takeLogin is for what the main server lends; "": nothing any more.
func (m *mainServer) takeLogin(k *conn, token string) error {
	m.mu.Lock()
	if m.k != k {
		m.mu.Unlock()
		return errors.New("Only the main server can lend its login")
	}
	m.login = token
	m.mu.Unlock()
	m.s.loginMoved()
	return nil
}

func (s *Server) loginMoved() {
	s.mu.Lock()
	all := slices.Clone(s.sessions)
	s.mu.Unlock()
	for _, h := range all {
		h.loginMoved()
	}
}

// lentLogin is the token to use here; "": this computer's own login.
func (m *mainServer) lentLogin() string {
	if name, _ := m.any(); name == "" { // it was removed
		return ""
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.login
}

// lentLogin is what the session's claude is to log in with. mu is held.
func (h *Session) lentLogin() string {
	if h.main == nil || h.setup.Account != "" { // that one has its own
		return ""
	}
	return h.main.lentLogin()
}

func (h *Session) loginEnv() []string {
	if t := h.lentLogin(); t != "" {
		return []string{claude.TokenEnv + t}
	}
	return nil
}

// loginMoved starts claude again with another login, once it is idle.
func (h *Session) loginMoved() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.run != nil && !h.stale && h.login != h.lentLogin() {
		h.reload(nil, false)
	}
}
