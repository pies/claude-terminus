package server

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"terminus/internal/claude"
	"terminus/internal/project"
	"terminus/internal/service"
	"terminus/internal/vault"
)

// AWS Vault. The server runs aws-vault and gives its sessions the credentials; what aws-vault asks
// the user goes to all clients, and any of them can answer. The app here says which command a session
// uses (Setup.Vault). For another device that is up to this computer's settings: a device names no
// command to run.

// VaultState is one aws-vault command, as clients show it.
type VaultState struct {
	ID string `json:"id"`
	vault.Status
	On  string `json:"on,omitempty"`  // the main server, whose it is; "": this one's
	For string `json:"for,omitempty"` // the other computer whose session waits for it
}

// VaultCall is what a client wants of one.
type VaultCall struct {
	ID      string `json:"id"`
	Command string `json:"command,omitempty"` // only from the app here: it may be a new one
	Do      string `json:"do"`                // want, unlock, renew, dismiss, answer; between two servers also get, present
	Answer  string `json:"answer,omitempty"`
	Here    bool   `json:"here,omitempty"` // present: somebody is
}

// VaultSettings say which sessions use AWS Vault: the app's, or a project's.
type VaultSettings struct {
	Command string `json:"command"` // e.g. "aws-vault exec --prompt ykman work -- env X=1"
	On      bool   `json:"on"`      // where a project doesn't say
}

func appStateFile() string { return filepath.Join(claude.StateHome(), "terminus", "state.json") }

func vaultFile() string { return filepath.Join(claude.StateHome(), "terminus", "vault.json") }

// SavedVault is what the app has set, or else terminus-server vault. folder: what holds for a
// session there, "" if it has no AWS Vault.
func SavedVault(folder string) (all VaultSettings, command string) {
	all, own := savedVaults()
	best := folderVault{command: all.command()}
	for _, r := range own {
		if inFolder(r.folder, folder) && len(r.folder) > len(best.folder) {
			best = r
		}
	}
	return all, best.command
}

type folderVault struct{ folder, command string } // no command: none

func (v VaultSettings) command() string {
	if !v.On {
		return ""
	}
	return strings.TrimSpace(v.Command)
}

// vaultRules is what holds everywhere (folder "") and in the projects that say something else. It is
// empty if there is no command at all.
func vaultRules() []folderVault {
	all, own := savedVaults()
	if strings.TrimSpace(all.Command) == "" && !slices.ContainsFunc(own, func(r folderVault) bool { return r.command != "" }) {
		return nil
	}
	return append([]folderVault{{"", all.command()}}, own...)
}

func savedVaults() (all VaultSettings, own []folderVault) {
	type window struct {
		Project *project.Project `json:"project"`
	}
	var st struct {
		Vault   *VaultSettings `json:"aws_vault"`
		Windows []window       `json:"windows"`
		Closed  []window       `json:"closed"`
	}
	claude.ReadJSON(appStateFile(), &st)
	if st.Vault != nil {
		all = *st.Vault
	} else {
		claude.ReadJSON(vaultFile(), &all)
	}
	for _, w := range append(st.Windows, st.Closed...) {
		if p := w.Project; p != nil && p.Folder != "" {
			v := all
			if p.Vault != nil {
				v.On = *p.Vault
			}
			if p.VaultCommand != "" {
				v.Command = p.VaultCommand
			}
			own = append(own, folderVault{p.Folder, v.command()})
		}
	}
	return all, own
}

// SetVault is for a computer without the app.
func SetVault(v VaultSettings) error { return writeJSON(vaultFile(), v) }

// startVaults is for a server that runs as a program.
func (s *Server) startVaults() {
	vault.Environ = func() []string { return append(os.Environ(), service.Environment()...) }
	v, err := vault.NewServer(filepath.Join(claude.StateHome(), "terminus"), s.changed)
	if err != nil {
		slog.Error("no AWS Vault", "error", err)
		return
	}
	v.AskOnlyIf(s.vaultUsed)
	s.vaults = v
	s.borrow()
}

// vaultUsed is whether an open session uses it, or one of another computer that asked not long ago.
func (s *Server) vaultUsed(id string) bool {
	s.mu.Lock()
	all := slices.Clone(s.sessions)
	s.mu.Unlock()
	for _, h := range all {
		h.mu.Lock()
		uses := !h.closed && h.vaultID() == id
		h.mu.Unlock()
		if uses {
			return true
		}
	}
	s.sharing.mu.Lock()
	defer s.sharing.mu.Unlock()
	a, ok := s.sharing.askedBy[id]
	return ok && time.Since(a.at) < askedLately
}

// askedLately: another computer doesn't say when its session is closed, but one that still needs AWS
// asks again.
const askedLately = 10 * time.Minute

// dropVaults stops asking the user for what no session waits for any more.
func (s *Server) dropVaults() {
	if s.vaults == nil {
		return
	}
	for id, v := range s.vaults.All() {
		if v.Status().Wanted && !s.vaultUsed(id) {
			slog.Info("AWS Vault is no longer needed: the sessions that use it are closed")
			v.Dismiss()
		}
	}
}

func (s *Server) vaultStates() (out []VaultState) {
	if s.vaults == nil {
		return nil
	}
	lent := map[string]bool{}
	if v := s.main.lent(); v != nil {
		for _, l := range v.Vaults {
			lent[l.ID] = true
			out = append(out, VaultState{ID: l.ID, Status: l.Status, On: s.main.name()})
		}
	}
	for id, v := range s.vaults.All() {
		if !lent[id] {
			st := v.Status()
			out = append(out, VaultState{ID: id, Status: st, For: s.askedBy(id, st)})
		}
	}
	return out
}

func (s *Server) vaultCall(c *VaultCall) error {
	if c == nil || s.vaults == nil {
		return errors.New("This server has no AWS Vault")
	}
	if v := s.main.lent(); v != nil && slices.ContainsFunc(v.Vaults, func(l vault.Lent) bool { return l.ID == c.ID }) {
		return s.main.vaultCall(c)
	}
	v := s.vaults.ByID(c.ID)
	if v == nil && c.Command != "" {
		v = s.vaults.Vault(c.Command)
	}
	if v == nil {
		return errors.New("There is no such AWS Vault here")
	}
	return doVault(v, c)
}

func doVault(v *vault.Vault, c *VaultCall) error {
	switch c.Do {
	case "want":
		v.Want()
	case "unlock":
		v.Unlock()
	case "renew":
		v.Renew()
	case "dismiss":
		v.Dismiss()
	case "answer":
		v.Answer(c.Answer)
	default:
		return errors.New("Unknown call to AWS Vault")
	}
	return nil
}

// present says that a client's user is there, or not: aws-vault asks for the YubiKey only when
// somebody is.
func (s *Server) present(k *conn, here bool) {
	s.presentFrom(k, here)
	go s.main.sayPresent()
}

// presentFrom: who is a client, or another computer with clients of its own.
func (s *Server) presentFrom(who any, here bool) {
	s.presentMu.Lock()
	if here {
		s.here[who] = true
	} else {
		delete(s.here, who)
	}
	any := len(s.here) > 0
	s.presentMu.Unlock()
	if s.vaults != nil {
		s.vaults.SetPresent(any)
	}
}

// vaultEnv is where a session gets its credentials. mu of the session is held, as for the rest.
func (h *Session) vaultEnv() []string {
	if id, lent := h.lentVault(); lent {
		return h.vaults.LentEnv(id)
	}
	if v := h.vault(); v != nil {
		return h.vaults.Env(v)
	}
	return nil
}

// lentVault is the main server's that it uses. ok: that one says it, "" is none.
func (h *Session) lentVault() (id string, ok bool) {
	if h.main == nil || h.vaults == nil {
		return "", false
	}
	return h.main.lentTo(h.setup.Cwd)
}

// vault is this computer's own.
func (h *Session) vault() *vault.Vault {
	if h.vaults == nil || h.setup.Vault == "" {
		return nil
	}
	return h.vaults.Vault(h.setup.Vault)
}

func (h *Session) vaultID() string {
	if id, lent := h.lentVault(); lent {
		return id
	}
	if h.vault() == nil {
		return ""
	}
	return vault.ID(h.setup.Vault)
}

func (h *Session) wantVault() {
	if id, lent := h.lentVault(); lent {
		if id != "" {
			go h.main.vaultCall(&VaultCall{ID: id, Do: "want"}) // if it isn't there, a request says so
		}
	} else if v := h.vault(); v != nil {
		v.Want()
	}
}

// vaultMoved has claude start again once it is idle, if the main server says something else than
// when it started.
func (h *Session) vaultMoved() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, lent := h.lentVault(); h.run != nil && !h.stale && (lent || h.lent) && h.vaultID() != h.usesVault {
		h.reload(nil, false)
	}
}
