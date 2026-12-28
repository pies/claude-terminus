package ui

import (
	"log/slog"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/server"
	"claude-terminus/internal/vault"
)

// AWS Vault runs in the server, for its sessions (internal/server/vaults.go), and what aws-vault asks
// is answered here. For sessions that run in the app itself, the app has an aws-vault of its own.

// vaulter is one aws-vault command: a *vault.Vault here, or a *farVault in a server.
type vaulter interface {
	Status() vault.Status
	Want()
	Unlock()
	Renew()
	Dismiss()
	Answer(text string)
}

type farVault struct {
	link    *link
	id      string
	command string // "" for another computer's: that one knows it

	answered int64 // the question that has its answer; the server says so a little later
}

// vault is the server's for a command, or for an ID that the server gave. It is the same one each time.
func (l *link) vault(id, command string) *farVault {
	v, _ := l.vaults.LoadOrStore(id, &farVault{link: l, id: id, command: command})
	return v.(*farVault)
}

func (v *farVault) Status() vault.Status { return v.state().Status }

func (v *farVault) state() server.VaultState {
	if o := v.link.over.Load(); o != nil {
		for _, s := range o.Vaults {
			if s.ID == v.id {
				if s.State == vault.Asking && s.Question == v.answered {
					s.State = vault.Busy
				}
				return s
			}
		}
	}
	return server.VaultState{}
}

func (v *farVault) do(what, answer string) {
	go func() {
		_, err := v.link.ask(server.Call{Do: "vault", Vault: &server.VaultCall{ID: v.id, Command: v.command, Do: what, Answer: answer}})
		if err != nil {
			slog.Warn("AWS Vault in the server", "do", what, "error", err)
		}
	}()
}

func (v *farVault) Want()    { v.do("want", "") }
func (v *farVault) Unlock()  { v.do("unlock", "") }
func (v *farVault) Renew()   { v.do("renew", "") }
func (v *farVault) Dismiss() { v.do("dismiss", "") }
func (v *farVault) Answer(text string) {
	v.answered = v.Status().Question
	v.do("answer", text)
	theApp.vaultNews()
}

// vaultPlace is where a vault asks for the touch, if that is not here.
func vaultPlace(v vaulter) string {
	f, ok := v.(*farVault)
	if !ok {
		return ""
	}
	if on := f.state().On; on == server.HostName() {
		return ""
	} else if on != "" { // the main server's
		return on
	}
	if f.link.way != nil {
		return f.link.name
	}
	return ""
}

// vaultFrom is the other computer whose session waits for the vault, or "".
func vaultFrom(v vaulter) string {
	if f, ok := v.(*farVault); ok {
		return f.state().For
	}
	return ""
}

// askedFromAway are those of this computer's server that a session on another computer waits for:
// that one needs no tab here.
func (a *App) askedFromAway() (all []vaulter) {
	if o := a.link.over.Load(); o != nil {
		for _, s := range o.Vaults {
			if s.For != "" {
				all = append(all, a.link.vault(s.ID, ""))
			}
		}
	}
	return all
}

// lentVault is the main server's vault for the sessions of this window, or nil. ok: AWS Vault is that
// one's, and not this computer's.
func (w *Window) lentVault() (v vaulter, ok bool) {
	if !w.app.link.serverVaults() {
		return nil, false
	}
	folder := ""
	if w.project != nil {
		folder = w.project.Folder
	}
	keeper, id := server.LentVault(folder)
	if keeper != "" && id != "" {
		return w.app.link.vault(id, ""), true
	}
	return nil, keeper != ""
}

// serverVaults is whether this computer's server has AWS Vault for its sessions: not one from before
// that, which still runs. Before the first connection, it is taken to.
func (l *link) serverVaults() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.client == nil || l.client.Vaults
}

// ownVaults are the app's own, made when a session needs one.
func (a *App) ownVaults() *vault.Server {
	if a.vaults == nil && !a.noVaults {
		s, err := vault.NewServer(filepath.Join(claude.StateHome(), "claude-terminus"), a.vaultNews)
		if err != nil {
			warn("no AWS Vault", err)
			a.noVaults = true
			return nil
		}
		s.SetPresent(a.here.Load())
		a.vaults = s
	}
	return a.vaults
}

// vaultFor is the one for a command, in the server or here. nil: it is no such command.
func (a *App) vaultFor(command string, inServer bool) vaulter {
	if _, ok := vault.Parse(command); !ok {
		return nil
	}
	if inServer && a.link.serverVaults() {
		return a.link.vault(vault.ID(command), command)
	}
	if s := a.ownVaults(); s != nil {
		if v := s.Vault(command); v != nil {
			return v
		}
	}
	return nil
}

// vaultNews updates the windows, soon. It is called from any goroutine.
func (a *App) vaultNews() {
	if a.vaultQueued.CompareAndSwap(false, true) {
		idle(func() {
			a.vaultQueued.Store(false)
			a.showVaults()
		})
	}
}

// vaultsIn is for a new overview of a server: its vaults may have changed.
func (l *link) vaultsIn(before, now *server.Overview) {
	var old []server.VaultState
	if before != nil {
		old = before.Vaults
	}
	sort := func(s []server.VaultState) []server.VaultState {
		s = slices.Clone(s)
		slices.SortFunc(s, func(a, b server.VaultState) int { return strings.Compare(a.ID, b.ID) })
		return s
	}
	if !reflect.DeepEqual(sort(old), sort(now.Vaults)) {
		theApp.vaultNews()
	}
}

// sayPresent tells the servers whether the user is at the app, and which session they look at: this
// computer's server, and those of others that have a tab here.
func (a *App) sayPresent(here bool) {
	at := ""
	for _, w := range a.windows {
		if c := w.current(); c != nil && w.IsActive() {
			at = c.S.ID
		}
	}
	if was := a.looksAt.Swap(&at); a.here.Swap(here) == here && was != nil && *was == at {
		return
	}
	if a.vaults != nil {
		a.vaults.SetPresent(here)
	}
	go a.link.present()
	for _, c := range a.computers {
		go c.link.present()
	}
}

func (l *link) present() {
	l.saying.Lock() // the last word is the newest
	defer l.saying.Unlock()
	here, at := theApp.here.Load(), ""
	if p := theApp.looksAt.Load(); p != nil && here {
		at = *p
	}
	l.mu.Lock()
	k := l.client
	l.mu.Unlock()
	if k == nil {
		return
	}
	any := l.way == nil
	l.tabs.Range(func(_, _ interface{}) bool { any = true; return false })
	if any || !here {
		k.Call(server.Call{Do: "present", Now: here, Text: at})
	}
}
