package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"terminus/internal/claude"
	"terminus/internal/vault"
)

// askingVault is an aws-vault that wants a passphrase.
const askingVault = `#!/bin/bash
case "$1" in list|clear) exit;; esac
printf 'Enter passphrase to unlock "keys": ' >&2
stty -echo; read -r p; stty echo; echo >&2
[ "$p" = sesame ] || { echo "aws-vault: error: aes.KeyUnwrap(): integrity check failed." >&2; exit 1; }
echo '{"Version":1,"AccessKeyId":"AK","SecretAccessKey":"SK","SessionToken":"T","Expiration":"2199-01-01T00:00:00Z"}'
`

// A session gets AWS credentials from the server, and another device can answer what aws-vault asks,
// but can't have the server run a command.
func TestVault(t *testing.T) {
	f, path, s := onNetwork(t)
	home := claude.Home
	claude.Home = t.TempDir()
	t.Cleanup(func() { claude.Home = home })
	t.Setenv("SHELL", "/bin/bash")
	t.Setenv("HOME", claude.Home)
	program := filepath.Join(claude.Home, "aws-vault")
	if err := os.WriteFile(program, []byte(askingVault), 0o700); err != nil {
		t.Fatal(err)
	}
	s.startVaults()
	t.Cleanup(s.vaults.Stop)
	command := program + " exec work"

	app := local(t, path)
	if !app.Vaults {
		t.Error("the server doesn't say that it has AWS Vault")
	}
	ask(t, app, Call{Do: "network", Text: "on"})
	r, err := Pair(newLink(t, app), "phone")
	if err != nil {
		t.Fatal(err)
	}
	var over atomic.Pointer[Overview]
	phone, err := r.Connect(func(_ *Update, o *Overview) {
		if o != nil {
			over.Store(o)
		}
	}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(phone.Close)
	ask(t, phone, Call{Do: "follow"})

	const other = "22222222-2222-4222-8222-222222222222"
	ask(t, app, Call{Do: "open", Open: &Open{ID: other, Setup: Setup{Cwd: "/", Vault: command}}})
	ask(t, phone, Call{Do: "present", Now: true})
	ask(t, app, Call{Do: "start", Key: other})
	asks := func(state vault.State) func() bool {
		return func() bool {
			o := over.Load()
			return o != nil && len(o.Vaults) == 1 && o.Vaults[0].ID == vault.ID(command) && o.Vaults[0].State == state
		}
	}
	eventually(t, "the phone is asked", asks(vault.Asking))
	if v := over.Load().Vaults[0]; !v.Hidden || !strings.Contains(v.Prompt, "passphrase") {
		t.Errorf("%+v", v)
	}
	ask(t, phone, Call{Do: "vault", Vault: &VaultCall{ID: vault.ID(command), Do: "answer", Answer: "sesame"}})
	eventually(t, "it is unlocked", func() bool { return over.Load().Vaults[0].Ready })

	env := map[string]string{}
	starts := f.starts()
	for _, e := range starts[len(starts)-1].Env {
		name, value, _ := strings.Cut(e, "=")
		env[name] = value
	}
	req, _ := http.NewRequest("GET", env["AWS_CONTAINER_CREDENTIALS_FULL_URI"], nil)
	req.Header.Set("Authorization", env["AWS_CONTAINER_AUTHORIZATION_TOKEN"])
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var got map[string]string
	if json.NewDecoder(res.Body).Decode(&got); got["AccessKeyId"] != "AK" {
		t.Errorf("%v", got)
	}

	if _, err := phone.Call(Call{Do: "vault", Vault: &VaultCall{ID: "x", Command: "touch /tmp/x exec y", Do: "unlock"}}); err == nil {
		t.Error("a device had a command run")
	}
	const third = "33333333-3333-4333-8333-333333333333"
	ask(t, phone, Call{Do: "open", Open: &Open{ID: third, Setup: Setup{Cwd: "/", Vault: "evil exec x"}}})
	if v := s.find(third).setup.Vault; v != "" {
		t.Errorf("a device chose the command %q", v)
	}
	phone.Close()
	eventually(t, "a device that is gone is not there", func() bool {
		s.presentMu.Lock()
		defer s.presentMu.Unlock()
		return len(s.here) == 0
	})
}

func TestSavedVault(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if _, c := SavedVault("/w"); c != "" {
		t.Errorf("%q", c)
	}
	SetVault(VaultSettings{"v exec a", true})
	if _, c := SavedVault("/w"); c != "v exec a" {
		t.Errorf("without the app: %q", c)
	}
	state := `{"aws_vault":{"command":"v exec b","on":false},"windows":[{"project":{"name":"W","folder":"/w","vault":true}}],
		"closed":[{"project":{"name":"X","folder":"/w/x","vault":true,"vault_command":"v exec c"}},{"project":{"name":"N","folder":"/w/n","vault":false}},{}]}`
	os.WriteFile(filepath.Join(claude.StateHome(), "terminus", "state.json"), []byte(state), 0o600)
	for folder, want := range map[string]string{"/": "", "/w": "v exec b", "/w/a": "v exec b", "/w/x/y": "v exec c", "/w/n": ""} {
		if _, c := SavedVault(folder); c != want {
			t.Errorf("%s: %q, not %q", folder, c, want)
		}
	}
}

// Once the sessions that need AWS are closed, nobody is asked for it any more.
func TestVaultOfClosedSession(t *testing.T) {
	_, path, s := onNetwork(t)
	home := claude.Home
	claude.Home = t.TempDir()
	t.Cleanup(func() { claude.Home = home })
	t.Setenv("SHELL", "/bin/bash")
	t.Setenv("HOME", claude.Home)
	program := filepath.Join(claude.Home, "aws-vault")
	if err := os.WriteFile(program, []byte(askingVault), 0o700); err != nil {
		t.Fatal(err)
	}
	s.startVaults()
	t.Cleanup(s.vaults.Stop)
	command := program + " exec work"
	app := local(t, path)
	const one, two = "22222222-2222-4222-8222-222222222222", "33333333-3333-4333-8333-333333333333"
	for _, id := range []string{one, two} {
		ask(t, app, Call{Do: "open", Open: &Open{ID: id, Setup: Setup{Cwd: "/", Vault: command}}})
	}
	ask(t, app, Call{Do: "present", Now: true})
	ask(t, app, Call{Do: "start", Key: one})
	v := s.vaults.ByID(vault.ID(command))
	eventually(t, "it asks", func() bool { return v.Status().State == vault.Asking })
	ask(t, app, Call{Do: "close", Key: one})
	s.dropVaults()
	if st := v.Status(); st.State != vault.Asking || !st.Wanted { // the other one still uses it
		t.Errorf("%+v", st)
	}
	ask(t, app, Call{Do: "close", Key: two})
	s.dropVaults()
	eventually(t, "it asks no more", func() bool { return v.Status().State == vault.Idle })
	ask(t, app, Call{Do: "present"})
	ask(t, app, Call{Do: "present", Now: true}) // the user comes back to the window
	time.Sleep(200 * time.Millisecond)
	if st := v.Status(); st.State != vault.Idle || st.Wanted {
		t.Errorf("asked again: %+v", st)
	}
}

// While nobody is at an app, the notice that AWS Vault needs them comes once until it is unlocked.
func TestVaultNoticeComesOnce(t *testing.T) {
	_, path, s := onNetwork(t)
	home := claude.Home
	claude.Home = t.TempDir()
	t.Cleanup(func() { claude.Home = home })
	t.Setenv("SHELL", "/bin/bash")
	t.Setenv("HOME", claude.Home)
	program := filepath.Join(claude.Home, "aws-vault")
	if err := os.WriteFile(program, []byte(askingVault), 0o700); err != nil {
		t.Fatal(err)
	}
	s.startVaults()
	t.Cleanup(s.vaults.Stop)
	command := program + " exec work"
	app := local(t, path)
	const id = "22222222-2222-4222-8222-222222222222"
	ask(t, app, Call{Do: "open", Open: &Open{ID: id, Setup: Setup{Cwd: "/", Vault: command}}})
	told := func() bool {
		s.lookForNotices()
		return len(s.notices.list().All) == 1
	}
	ask(t, app, Call{Do: "start", Key: id})
	eventually(t, "it is told", told)
	v := s.vaults.ByID(vault.ID(command))
	if !told() {
		t.Error("it went by itself")
	}
	ask(t, app, Call{Do: "present", Now: true})
	eventually(t, "it asks", func() bool { return v.Status().State == vault.Asking })
	if told() {
		t.Error("told at the app")
	}
	ask(t, app, Call{Do: "present"})
	if told() {
		t.Error("told once more")
	}
	v.Answer("sesame")
	eventually(t, "it is unlocked", func() bool { s.lookForNotices(); return v.Status().Ready })
	s.lookForNotices()
	if len(s.vaultTold) != 0 {
		t.Error("the next time it isn't told")
	}
}
