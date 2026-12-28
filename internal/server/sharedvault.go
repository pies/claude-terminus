package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/vault"
)

// AWS Vault is the main server's, for the sessions on all computers, so that one login is enough. It
// tells the others which sessions use it, and how each aws-vault is. A session there asks its own
// server for credentials, that one asks the main server (as for the to-do list: Reply.Ask), and only
// those that last for a short time go over the connection. The commands, the keys and the passphrase
// stay on the main server.
//
// If the main server has no command for aws-vault, the others use their own.

// SharedVaults is what the main server tells.
type SharedVaults struct {
	Rules  []VaultRule  `json:"rules,omitempty"` // none: it has no AWS Vault
	Vaults []vault.Lent `json:"vaults,omitempty"`
}

// VaultRule says what the sessions in a folder use. That of the longest folder holds.
type VaultRule struct {
	Folder string `json:"folder"`          // "~/x" in the home folder, whatever that is there; "": everywhere else
	Vault  string `json:"vault,omitempty"` // its ID; "": none
}

func (v *SharedVaults) of(folder string) string { return v.in(claude.Home, folder) }

func (v *SharedVaults) in(home, folder string) string {
	best := VaultRule{}
	for _, r := range v.Rules {
		at := r.Folder
		if rest, ok := strings.CutPrefix(at, "~"); ok {
			at = filepath.Join(home, rest)
		}
		if at == "" && best.Folder == "" || at != "" && inFolder(at, folder) && len(at) > len(best.Folder) {
			best = VaultRule{at, r.Vault}
		}
	}
	return best.Vault
}

func inFolder(parent, folder string) bool {
	if folder == "" {
		return false
	}
	rel, err := filepath.Rel(parent, folder)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}

func sharedVaultFile() string {
	return filepath.Join(claude.StateHome(), "claude-terminus", "main-vault.json")
}

// LentVault is what sessions in a folder use if AWS Vault is the main server's, whose name is keeper;
// that is "" if it is this computer's own.
func LentVault(folder string) (keeper, id string) {
	var v SharedVaults
	if claude.ReadJSON(sharedVaultFile(), &v); len(v.Rules) == 0 {
		return "", ""
	}
	if keeper = ListKeeper(); keeper == "" {
		return "", ""
	}
	return keeper, v.of(folder)
}

// --- the main server's side -----------------------------------------------------------------

const vaultRulesLast = time.Minute // then ~/.aws/config is read again

// vaultShare is the settings as the others get them.
type vaultShare struct {
	mu      sync.Mutex
	from    string // the files' state when they were read
	at      time.Time
	rules   []VaultRule
	lend    []vault.Lent     // without the status
	askedBy map[string]asker // by vault
}

// share is what the others are told.
func (s *Server) share() *SharedVaults {
	if s.vaults == nil {
		return &SharedVaults{}
	}
	c := &s.sharing
	c.mu.Lock()
	defer c.mu.Unlock()
	from := ""
	for _, f := range []string{appStateFile(), vaultFile()} {
		if st, err := os.Stat(f); err == nil {
			from += fmt.Sprint(st.ModTime().UnixNano(), " ", st.Size(), ";")
		}
	}
	if from != c.from || time.Since(c.at) > vaultRulesLast {
		c.from, c.at, c.rules, c.lend = from, time.Now(), nil, nil
		for _, r := range vaultRules() {
			id := ""
			if l, ok := s.vaults.Lend(r.command); ok {
				id = l.ID
				if !slices.ContainsFunc(c.lend, func(o vault.Lent) bool { return o.ID == id }) {
					c.lend = append(c.lend, l)
				}
			}
			at := r.folder
			if at != "" && inFolder(claude.Home, at) {
				rel, _ := filepath.Rel(claude.Home, at)
				at = filepath.Join("~", rel)
			}
			c.rules = append(c.rules, VaultRule{at, id})
		}
	}
	out := &SharedVaults{Rules: c.rules, Vaults: slices.Clone(c.lend)}
	for i, l := range out.Vaults {
		if v := s.vaults.ByID(l.ID); v != nil {
			out.Vaults[i].Status = v.Status()
		}
	}
	return out
}

// shareVaults tells a computer, now and at each change, until lost is closed.
func (s *Server) shareVaults(k *Client, every time.Duration, lost <-chan struct{}) {
	news, stop := s.listen()
	defer stop()
	var last []byte
	for {
		now := s.share()
		if data, _ := json.Marshal(now); !bytes.Equal(data, last) {
			if _, err := k.Call(Call{Do: "main-vaults", Vaults: now}); err != nil {
				if !errors.Is(err, ErrLost) {
					slog.Warn("a computer doesn't take AWS Vault from here", "error", err)
				}
				return
			}
			last = data
		}
		select {
		case <-news:
		case <-time.After(every):
		case <-lost:
			return
		}
		select {
		case <-time.After(overviewPause):
		case <-lost:
			return
		}
	}
}

// askedVault does what another computer wants of a vault here. h stands for that one's users.
func (s *Server) askedVault(h *holding, computer string, c *VaultCall) (*vault.Credentials, error) {
	if s.vaults == nil {
		return nil, errors.New("The main server has no AWS Vault")
	}
	if c.Do == "present" {
		s.presentFrom(h, c.Here)
		return nil, nil
	}
	v := s.vaults.ByID(c.ID)
	if v == nil || !slices.ContainsFunc(s.share().Vaults, func(l vault.Lent) bool { return l.ID == c.ID }) {
		return nil, errors.New("The main server has no such AWS Vault now")
	}
	if c.Do == "get" || c.Do == "want" {
		s.sharing.mu.Lock()
		if s.sharing.askedBy == nil {
			s.sharing.askedBy = map[string]asker{}
		}
		s.sharing.askedBy[c.ID] = asker{computer, time.Now()}
		s.sharing.mu.Unlock()
	}
	if c.Do == "get" {
		ctx, cancel := context.WithTimeout(context.Background(), vault.Patience)
		defer cancel()
		return v.Get(ctx)
	}
	return nil, doVault(v, c)
}

// askedBy is the computer that waits for a vault here.
func (s *Server) askedBy(id string, st vault.Status) string {
	s.sharing.mu.Lock()
	defer s.sharing.mu.Unlock()
	a := s.sharing.askedBy[id]
	if st.Ready || st.State == vault.Idle && !st.Wanted {
		if time.Since(a.at) > 5*time.Second { // else it only begins
			delete(s.sharing.askedBy, id)
		}
		return ""
	}
	return a.computer
}

type asker struct {
	computer string
	at       time.Time
}

// --- on the others ------------------------------------------------------------------------------

func (m *mainServer) readVaults() {
	var v SharedVaults
	if claude.ReadJSON(m.vaultFile, &v); len(v.Rules) > 0 {
		m.vaults = &v
		m.away()
	}
}

// away: how they are now is not known. mu is held.
func (m *mainServer) away() {
	if m.vaults == nil {
		return
	}
	now := *m.vaults
	now.Vaults = slices.Clone(now.Vaults)
	for i := range now.Vaults {
		now.Vaults[i].Status = vault.Status{Message: m.saved.Name + " is not connected now"}
	}
	m.vaults = &now
}

// lent is the main server's vaults, nil if this computer uses its own.
func (m *mainServer) lent() *SharedVaults {
	m.mu.Lock()
	v := m.vaults
	m.mu.Unlock()
	if v == nil || m.name() == "" {
		return nil
	}
	return v
}

// lentTo is the vault of the sessions in a folder. ok: the main server says it, "" is none.
func (m *mainServer) lentTo(folder string) (id string, ok bool) {
	if v := m.lent(); v != nil {
		return v.of(folder), true
	}
	return "", false
}

// takeVaults is for what the main server tells.
func (m *mainServer) takeVaults(k *conn, v *SharedVaults) error {
	if v == nil {
		return errors.New("Nothing was told")
	}
	kept := SharedVaults{Rules: v.Rules, Vaults: slices.Clone(v.Vaults)}
	for i := range kept.Vaults {
		kept.Vaults[i].Status = vault.Status{}
	}
	m.mu.Lock()
	if m.k != k {
		m.mu.Unlock()
		return errors.New("Only the main server can share its AWS Vault")
	}
	var before SharedVaults
	claude.ReadJSON(m.vaultFile, &before)
	a, _ := json.Marshal(before)
	b, _ := json.Marshal(kept)
	var err error
	if !bytes.Equal(a, b) {
		err = writeJSON(m.vaultFile, kept)
	}
	if m.s.vaults != nil {
		m.s.vaults.Borrow(v.Vaults, m.credentials) // before a session is told to use one
	}
	if m.vaults = v; len(v.Rules) == 0 {
		m.vaults = nil
	}
	m.mu.Unlock()
	m.s.borrow()
	go m.sayPresent()
	return err
}

// borrow has the sessions here use what the main server lends, if it does. It is called again and
// again: the main server can also be gone for good.
func (s *Server) borrow() {
	if s.vaults == nil {
		return
	}
	var all []vault.Lent
	if v := s.main.lent(); v != nil {
		all = v.Vaults
	}
	s.vaults.Borrow(all, s.main.credentials)
	s.mu.Lock()
	sessions := slices.Clone(s.sessions)
	s.mu.Unlock()
	for _, h := range sessions {
		h.vaultMoved()
	}
	s.changed()
}

// credentials is for a session here that asks for them.
func (m *mainServer) credentials(ctx context.Context, id string) (*vault.Credentials, error) {
	for {
		told, err := m.send(ctx, MCPCall{Vault: &VaultCall{ID: id, Do: "get"}})
		switch {
		case errors.Is(err, errMainAway) || errors.Is(err, errMainLost): // it can have started again
			wait, cancel := context.WithTimeout(ctx, findAgain+5*time.Second)
			back := m.connected(wait)
			cancel()
			if back {
				continue
			}
			return nil, fmt.Errorf("AWS Vault is on %s, the main server, which is not connected now. Try again later", m.name())
		case err != nil:
			return nil, fmt.Errorf("AWS Vault on %s, the main server, gave no answer. The user may have to unlock it; ask them, then try again", m.name())
		case told.Error != "":
			return nil, errors.New(told.Error)
		case told.AWS == nil || told.AWS.AccessKeyId == "":
			return nil, errors.New("The main server gave no credentials: it may be of an earlier version")
		}
		return told.AWS, nil
	}
}

func (m *mainServer) connected(ctx context.Context) bool {
	for {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(200 * time.Millisecond):
		}
		m.mu.Lock()
		k := m.k
		m.mu.Unlock()
		if k != nil {
			return true
		}
	}
}

// vaultCall passes on what a client here wants of the main server's.
func (m *mainServer) vaultCall(c *VaultCall) error {
	ctx, cancel := context.WithTimeout(context.Background(), mainWait)
	defer cancel()
	told, err := m.send(ctx, MCPCall{Vault: &VaultCall{ID: c.ID, Do: c.Do, Answer: c.Answer}})
	if err != nil {
		return fmt.Errorf("AWS Vault is on %s: %w", m.name(), err)
	}
	if told.Error != "" {
		return errors.New(told.Error)
	}
	return nil
}

// sayPresent tells the main server whether somebody is at a client of this one.
func (m *mainServer) sayPresent() {
	m.saying.Lock() // the last word is the newest
	defer m.saying.Unlock()
	if m.lent() == nil {
		return
	}
	m.s.presentMu.Lock()
	here := len(m.s.here) > 0
	m.s.presentMu.Unlock()
	m.mu.Lock()
	k := m.k
	m.mu.Unlock()
	if k == nil || m.saidTo == k && m.said == here || m.saidTo != k && !here {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), mainWait)
	defer cancel()
	if _, err := m.send(ctx, MCPCall{Vault: &VaultCall{Do: "present", Here: here}}); err == nil {
		m.saidTo, m.said = k, here
	}
}
