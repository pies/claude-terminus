package ui

import (
	"log/slog"
	"reflect"
	"slices"
	"strings"

	"claude-terminus/internal/server"
	"claude-terminus/internal/vault"
)

// AWS Vault runs in the servers, for their sessions (internal/server/vaults.go), and what aws-vault
// asks is answered here.

// farVault is one aws-vault command in a server.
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
func vaultPlace(v *farVault) string {
	if on := v.state().On; on == server.HostName() {
		return ""
	} else if on != "" { // the main server's
		return on
	}
	if v.link.way != nil {
		return v.link.name
	}
	return ""
}

// vaultFrom is the other computer whose session waits for the vault, or "".
func vaultFrom(v *farVault) string { return v.state().For }

// askedFromAway are those of this computer's server that a session on another computer waits for:
// that one needs no tab here.
func (a *App) askedFromAway() (all []*farVault) {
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
func (w *Window) lentVault() (v *farVault, ok bool) {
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
