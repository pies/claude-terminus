package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/vault"
)

func (s *station) vaultsOn(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", s.dir)
	s.startVaults()
	t.Cleanup(s.vaults.Stop)
}

// awsOf asks for credentials as a session that was started does.
func awsOf(t *testing.T, o claude.Options) (code int, got map[string]string) {
	t.Helper()
	env := map[string]string{}
	for _, e := range o.Env {
		name, value, _ := strings.Cut(e, "=")
		env[name] = value
	}
	req, err := http.NewRequest("GET", env["AWS_CONTAINER_CREDENTIALS_FULL_URI"], nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", env["AWS_CONTAINER_AUTHORIZATION_TOKEN"])
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	json.NewDecoder(res.Body).Decode(&got)
	return res.StatusCode, got
}

// The desk is the main server and has AWS Vault; a session in the attic uses it.
func TestSharedVault(t *testing.T) {
	attic, desk := stationAt(t), stationAt(t)
	home := t.TempDir()
	t.Setenv("SHELL", "/bin/bash")
	t.Setenv("HOME", home)
	program := filepath.Join(home, "aws-vault")
	if err := os.WriteFile(program, []byte(askingVault), 0o700); err != nil {
		t.Fatal(err)
	}
	shop, plain := filepath.Join(home, "shop"), filepath.Join(home, "plain")
	os.Mkdir(shop, 0o700)
	os.Mkdir(plain, 0o700)
	command := program + " exec work"
	id := vault.ID(command)

	link := attic.link(t)
	attic.vaultsOn(t)
	k := desk.enter(t)
	desk.vaultsOn(t)
	settings := `{"aws_vault":{"command":"` + command + `","on":true},"windows":[{"project":{"name":"P","folder":"` + plain + `","vault":false}}]}`
	os.WriteFile(filepath.Join(desk.dir, "claude-terminus", "state.json"), []byte(settings), 0o600)
	ask(t, k, Call{Do: "add-computer", Text: link, Work: true})
	hold := func() (stop func()) {
		done := make(chan struct{})
		go desk.serveLists(20*time.Millisecond, done)
		return func() { close(done) }
	}
	stop := hold()
	eventually(t, "the attic is told", func() bool { return attic.main.lent() != nil })
	if got, _ := attic.main.lentTo(plain); got != "" {
		t.Error("a project without AWS Vault has it in the attic")
	}
	data, _ := json.Marshal(attic.main.lent())
	if strings.Contains(string(data), program) {
		t.Errorf("the command went over: %s", data)
	}

	// Sessions there: one with, one without.
	far, err := via(desk, []string{ask(t, k, Call{Do: "computers"}).Computers[0].ID}, func(*Update, *Overview) {}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(far.Close)
	ask(t, k, Call{Do: "present", Now: true})
	open := func(id, cwd string) claude.Options {
		n := len(attic.f.starts())
		key := ask(t, far, Call{Do: "open", Open: &Open{ID: id, Setup: Setup{Cwd: cwd}}}).Key
		ask(t, far, Call{Do: "start", Key: key})
		eventually(t, "claude starts", func() bool { return len(attic.f.starts()) > n })
		return attic.f.starts()[n]
	}
	without := open("11111111-2222-4333-8444-555555555555", plain)
	if slices.ContainsFunc(without.Env, func(e string) bool { return strings.HasPrefix(e, "AWS_") }) {
		t.Errorf("%q", without.Env)
	}
	const sid = "21111111-2222-4333-8444-555555555555"
	with := open(sid, shop)
	if !slices.Contains(with.Env, "AWS_VAULT=work") {
		t.Errorf("%q", with.Env)
	}

	// The desk asks its user; the attic shows the same, and what is answered there counts too.
	state := func(s *station) VaultState {
		for _, v := range s.vaultStates() {
			if v.ID == id {
				return v
			}
		}
		return VaultState{}
	}
	eventually(t, "the desk asks", func() bool { return state(desk).State == vault.Asking })
	if v := state(desk); v.For == "" || v.On != "" {
		t.Errorf("%+v", v)
	}
	eventually(t, "the attic shows it", func() bool { return state(attic).State == vault.Asking })
	if v := state(attic); v.On == "" || !v.Hidden {
		t.Errorf("%+v", v)
	}
	if _, err := far.Call(Call{Do: "vault", Vault: &VaultCall{ID: id, Do: "answer", Answer: "sesame"}}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "it is unlocked", func() bool { return state(desk).Ready && state(attic).Ready })
	if code, got := awsOf(t, with); code != 200 || got["AccessKeyId"] != "AK" || got["Token"] != "T" {
		t.Errorf("%d %v", code, got)
	}
	if v := state(desk); v.For != "" {
		t.Errorf("it still waits: %+v", v)
	}

	// Without the main server, those that last are used on.
	stop()
	eventually(t, "the main server is gone", func() bool { return strings.Contains(state(attic).Message, "not connected") })
	if code, got := awsOf(t, with); code != 200 || got["AccessKeyId"] != "AK" {
		t.Errorf("%d %v", code, got)
	}
	defer hold()()
	eventually(t, "it is back", func() bool { return state(attic).Ready })

	// Turned off on the desk, it is off in the attic: the session starts again without it.
	n := len(attic.f.starts())
	os.WriteFile(filepath.Join(desk.dir, "claude-terminus", "state.json"), []byte(strings.Replace(settings, `"on":true`, `"on":false`, 1)), 0o600)
	eventually(t, "the session starts again", func() bool { return len(attic.f.starts()) > n })
	if o := attic.f.starts()[n]; o.SessionID != sid || slices.ContainsFunc(o.Env, func(e string) bool { return strings.HasPrefix(e, "AWS_") }) {
		t.Errorf("%s %q", o.SessionID, o.Env)
	}

	// What is no vault of the desk's can't be asked for, and only the main server can lend.
	if told, err := attic.main.send(t.Context(), MCPCall{Vault: &VaultCall{ID: vault.ID("evil exec x"), Command: "evil exec x", Do: "get"}}); err != nil || told.Error == "" {
		t.Errorf("%+v %v", told, err)
	}
	if _, err := far.Call(Call{Do: "main-vaults", Vaults: &SharedVaults{Rules: []VaultRule{{"", "x"}}}}); err == nil {
		t.Error("a client lent a vault")
	}

	// Forgotten by the desk, the attic uses its own.
	t.Setenv("XDG_STATE_HOME", desk.dir)
	ask(t, k, Call{Do: "forget-computer", Text: ask(t, k, Call{Do: "computers"}).Computers[0].ID})
	eventually(t, "the attic is on its own", func() bool { return attic.main.lent() == nil })
}

func TestVaultRules(t *testing.T) {
	v := SharedVaults{Rules: []VaultRule{{"", "all"}, {"~/w", "w"}, {"~/w/x", ""}, {"/srv", "srv"}}}
	for folder, want := range map[string]string{"": "all", "/": "all", "/home/b": "all", "/home/b/w": "w", "/home/b/ww": "all", "/home/b/w/x/y": "", "/srv/a": "srv", "/home/a/w": "all"} {
		if got := v.in("/home/b", folder); got != want {
			t.Errorf("%q: %q, not %q", folder, got, want)
		}
	}
}
