package server

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/project"
	"claude-terminus/internal/service"
	"claude-terminus/internal/vault"
)

// AWS Vault. The server runs aws-vault and gives its sessions the credentials; what aws-vault asks
// the user goes to all clients, and any of them can answer. The app here says which command a session
// uses (Setup.Vault). For another device that is up to this computer's settings: a device names no
// command to run.

// VaultState is one aws-vault command, as clients show it.
type VaultState struct {
	ID string `json:"id"`
	vault.Status
}

// VaultCall is what a client wants of one.
type VaultCall struct {
	ID      string `json:"id"`
	Command string `json:"command,omitempty"` // only from the app here: it may be a new one
	Do      string `json:"do"`                // want, unlock, renew, dismiss, answer
	Answer  string `json:"answer,omitempty"`
}

// VaultSettings say which sessions use AWS Vault: the app's, or a project's.
type VaultSettings struct {
	Command string `json:"command"` // e.g. "aws-vault exec --prompt ykman work -- env X=1"
	On      bool   `json:"on"`      // where a project doesn't say
}

func vaultFile() string { return filepath.Join(claude.StateHome(), "claude-terminus", "vault.json") }

// SavedVault is what the app has set, or else terminus-server vault. folder: what holds for a
// session there, "" if it has no AWS Vault.
func SavedVault(folder string) (all VaultSettings, command string) {
	type window struct {
		Project *project.Project `json:"project"`
	}
	var st struct {
		Vault   *VaultSettings `json:"aws_vault"`
		Windows []window       `json:"windows"`
		Closed  []window       `json:"closed"`
	}
	claude.ReadJSON(filepath.Join(claude.StateHome(), "claude-terminus", "state.json"), &st)
	if st.Vault != nil {
		all = *st.Vault
	} else {
		claude.ReadJSON(vaultFile(), &all)
	}
	on, command := all.On, all.Command
	var best *project.Project
	for _, w := range append(st.Windows, st.Closed...) {
		if p := w.Project; p != nil && p.Folder != "" && p.Has("", folder) && (best == nil || len(p.Folder) > len(best.Folder)) {
			best = p
		}
	}
	if best != nil {
		if best.Vault != nil {
			on = *best.Vault
		}
		if best.VaultCommand != "" {
			command = best.VaultCommand
		}
	}
	if !on {
		command = ""
	}
	return all, strings.TrimSpace(command)
}

// SetVault is for a computer without the app.
func SetVault(v VaultSettings) error { return writeJSON(vaultFile(), v) }

// startVaults is for a server that runs as a program.
func (s *Server) startVaults() {
	vault.Environ = func() []string { return append(os.Environ(), service.Environment()...) }
	v, err := vault.NewServer(filepath.Join(claude.StateHome(), "claude-terminus"), s.changed)
	if err != nil {
		slog.Error("no AWS Vault", "error", err)
		return
	}
	s.vaults = v
}

func (s *Server) vaultStates() (out []VaultState) {
	if s.vaults == nil {
		return nil
	}
	for id, v := range s.vaults.All() {
		out = append(out, VaultState{id, v.Status()})
	}
	return out
}

func (s *Server) vaultCall(c *VaultCall) error {
	if c == nil || s.vaults == nil {
		return errors.New("This server has no AWS Vault")
	}
	v := s.vaults.ByID(c.ID)
	if v == nil && c.Command != "" {
		v = s.vaults.Vault(c.Command)
	}
	if v == nil {
		return errors.New("There is no such AWS Vault here")
	}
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
	s.presentMu.Lock()
	if here {
		s.here[k] = true
	} else {
		delete(s.here, k)
	}
	any := len(s.here) > 0
	s.presentMu.Unlock()
	if s.vaults != nil {
		s.vaults.SetPresent(any)
	}
}

// vaultEnv is where a session gets its credentials. mu of the session is held.
func (h *Session) vaultEnv() []string {
	if v := h.vault(); v != nil {
		return h.vaults.Env(v)
	}
	return nil
}

func (h *Session) vault() *vault.Vault {
	if h.vaults == nil || h.setup.Vault == "" {
		return nil
	}
	return h.vaults.Vault(h.setup.Vault)
}

func (h *Session) vaultID() string {
	if h.vault() == nil {
		return ""
	}
	return vault.ID(h.setup.Vault)
}
