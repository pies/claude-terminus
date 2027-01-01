package vault

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"terminus/internal/claude"
)

func TestParse(t *testing.T) {
	c, ok := Parse(`TTL=12h aws-vault --debug exec --prompt ykman --ecs-server -d 2h work -- env X='a b' Y= sh -c "x"`)
	if !ok || c.Binary != "aws-vault" || c.Profile != "work" || !slices.Equal(c.Env, []string{"TTL=12h"}) ||
		!slices.Equal(c.Flags, []string{"--debug", "--prompt", "ykman", "-d", "2h"}) || !slices.Equal(c.Tab, []string{"X=a b", "Y="}) {
		t.Errorf("%+v %v", c, ok)
	}
	for _, bad := range []string{"", "aws-vault", "aws-vault list", "aws-vault exec", "exec work", "aws-vault exec -- env"} {
		if c, ok := Parse(bad); ok {
			t.Errorf("%q: %+v", bad, c)
		}
	}
}

func TestList(t *testing.T) {
	list := `Profile                  Credentials              Sessions
=======                  ===========              ========
base                     base                     sts.GetSessionToken:11h3m2s
other                    other                    sts.GetSessionToken:12h0m0s
role                     -                        sts.AssumeRole:53m1s
`
	if left, owner := cached(list, []string{"role", "base"}); left != 11*time.Hour+3*time.Minute+2*time.Second || owner != "base" {
		t.Error(left, owner)
	}
	if left, owner := cached(list, []string{"x", "y"}); left != 0 || owner != "y" {
		t.Error(left, owner)
	}
	if got := Left(11*time.Hour + 3*time.Minute); got != "11 h 3 min left" {
		t.Error(got)
	}
}

const fake = `#!/bin/bash
cd "$(dirname "$0")"
echo "$*" >> log
case "$1" in
list) cat list 2>/dev/null; exit;;
clear) rm -f list; exit;;
esac
if [ ! -s list ]; then
  echo "Touch your YubiKey..." >&2
  for i in $(seq 8); do [ -e touched ] && break; sleep 0.05; done
  if [ ! -e touched ]; then
    echo "Error: Touch timed out!" >&2
    echo "aws-vault: error: exec: failed: ykman: exit status 1" >&2
    exit 1
  fi
fi
if [ -e pass ]; then
  printf 'Enter passphrase to unlock "keys": ' >&2
  stty -echo; read -r p; stty echo; echo >&2
  if [ "$p" != "$(cat pass)" ]; then echo "aws-vault: error: aes.KeyUnwrap(): integrity check failed." >&2; exit 1; fi
fi
echo "base base sts.GetSessionToken:11h0m0s" > list
echo "{\"Version\":1,\"AccessKeyId\":\"AK\",\"SecretAccessKey\":\"SK\",\"SessionToken\":\"T\",\"Expiration\":\"$(date -u -d '+1 hour' +%FT%TZ 2>/dev/null || date -u -v+1H +%FT%TZ)\"}"
`

type tester struct {
	*testing.T
	dir string
	s   *Server
	v   *Vault
}

func setup(t *testing.T) *tester {
	dir := t.TempDir()
	claude.Home = dir
	t.Setenv("SHELL", "/bin/bash")
	t.Setenv("HOME", dir)
	t.Setenv("AWS_CONFIG_FILE", filepath.Join(dir, "config"))
	k := &tester{T: t, dir: dir}
	k.write("config", "[profile role]\nsource_profile = base # a note\n[profile  base]\nregion=eu-west-1\n")
	k.write("aws-vault", fake)
	os.Chmod(filepath.Join(dir, "aws-vault"), 0o755)
	s, err := NewServer(filepath.Join(dir, "state"), func() {})
	if err != nil {
		t.Fatal(err)
	}
	k.s = s
	k.v = s.Vault(dir + "/aws-vault exec --ecs-server role -- env X=1")
	return k
}

func (k *tester) write(name, text string) {
	if err := os.WriteFile(filepath.Join(k.dir, name), []byte(text), 0o600); err != nil {
		k.Fatal(err)
	}
}

func (k *tester) calls() int {
	data, _ := os.ReadFile(filepath.Join(k.dir, "log"))
	return strings.Count(string(data), "export")
}

func (k *tester) until(what string, f func(Status) bool) Status {
	k.Helper()
	for range 2000 { // a busy computer takes its time with the login shells
		if st := k.v.Status(); f(st) {
			return st
		}
		time.Sleep(10 * time.Millisecond)
	}
	k.Fatalf("never %s: %+v", what, k.v.Status())
	return Status{}
}

func (k *tester) request(token string) (int, map[string]string) {
	k.Helper()
	env := map[string]string{}
	for _, e := range k.s.Env(k.v) {
		name, value, _ := strings.Cut(e, "=")
		env[name] = value
	}
	if env["AWS_VAULT"] != "role" || env["AWS_REGION"] != "eu-west-1" || env["X"] != "1" {
		k.Errorf("%v", env)
	}
	req, _ := http.NewRequest("GET", env["AWS_CONTAINER_CREDENTIALS_FULL_URI"], nil)
	req.Header.Set("Authorization", env["AWS_CONTAINER_AUTHORIZATION_TOKEN"]+token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		k.Fatal(err)
	}
	defer res.Body.Close()
	out := map[string]string{}
	json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

// The YubiKey isn't touched in time; a click asks again.
func TestTouch(t *testing.T) {
	k := setup(t)
	k.s.SetPresent(true)
	if code, _ := k.request("x"); code != 403 {
		t.Error("wrong token", code)
	}
	if code, out := k.request(""); code != 503 || !strings.Contains(out["message"], "Terminus") {
		t.Error(code, out)
	}
	st := k.v.Status()
	if st.State != Locked || st.Message != "The YubiKey was not touched in time" || !st.Wanted {
		t.Errorf("%+v", st)
	}
	if n := k.calls(); n != 1 {
		t.Error("calls", n)
	}
	if code, _ := k.request(""); code != 503 || k.calls() != 1 {
		t.Error("asked again at once", code)
	}
	k.v.Unlock()
	k.until("touch", func(s Status) bool { return s.State == Touch })
	k.write("touched", "")
	if code, out := k.request(""); code != 200 || out["Token"] != "T" || out["AccessKeyId"] != "AK" {
		t.Error(code, out)
	}
	st = k.until("ready", func(s Status) bool { return s.State == Idle })
	if !st.Ready || st.Wanted || time.Until(st.Until) < 10*time.Hour {
		t.Errorf("%+v", st)
	}
	if k.request(""); k.calls() != 2 {
		t.Error("calls", k.calls())
	}
	log, _ := os.ReadFile(filepath.Join(k.dir, "state", "aws-vault.log"))
	if !strings.Contains(string(log), "timed out") || strings.Contains(string(log), "SK") {
		t.Error(string(log))
	}
}

// Nobody is there: it waits for them instead of giving up, and goes on when they come.
func TestAway(t *testing.T) {
	k := setup(t)
	k.write("touched", "")
	got := make(chan int)
	go func() { code, _ := k.request(""); got <- code }()
	k.until("locked", func(s Status) bool { return s.State == Locked && s.Wanted })
	time.Sleep(400 * time.Millisecond)
	if k.calls() != 0 {
		t.Error("asked for the key while nobody was there")
	}
	k.s.SetPresent(true)
	if code := <-got; code != 200 {
		t.Error(code)
	}
	// With a session that still lasts it doesn't need them.
	k.s.SetPresent(false)
	k.v.update(func() { k.v.creds = nil })
	if code, _ := k.request(""); code != 200 || k.calls() != 2 {
		t.Error(code, k.calls())
	}
}

func TestPassphrase(t *testing.T) {
	k := setup(t)
	k.write("touched", "")
	k.write("pass", "open sesame")
	k.s.SetPresent(true)
	k.v.Want()
	st := k.until("asking", func(s Status) bool { return s.State == Asking })
	if !st.Hidden || !strings.Contains(st.Prompt, "passphrase") {
		t.Errorf("%+v", st)
	}
	k.v.Answer("wrong")
	if st := k.until("asking again", func(s Status) bool { return s.State == Asking && k.calls() == 2 }); st.Message != wrongPass {
		t.Errorf("%+v", st)
	}
	k.v.Answer("open sesame")
	k.until("ready", func(s Status) bool { return s.Ready })
	k.until("idle", func(s Status) bool { return s.State == Idle })
	// It is remembered: a new session takes a touch only.
	k.v.Renew()
	k.until("renewed", func(s Status) bool { return k.calls() == 3 && s.State == Idle })
	if _, err := os.Stat(filepath.Join(k.dir, "list")); err != nil {
		t.Error("no new session", k.v.Status())
	}
	log, _ := os.ReadFile(filepath.Join(k.dir, "state", "aws-vault.log"))
	if strings.Contains(string(log), "sesame") {
		t.Error("the passphrase is in the log")
	}
	// Dismissed while it asks.
	k.v.update(func() { k.v.pass, k.v.creds = "", nil })
	k.v.Want()
	k.until("asking", func(s Status) bool { return s.State == Asking })
	k.v.Dismiss()
	if st := k.until("idle", func(s Status) bool { return s.State == Idle }); st.Wanted || st.Ready {
		t.Errorf("%+v", st)
	}
}

// Sessions can outlive the app: after its restart they find it at the same address. A second app
// at the same time has one of its own.
func TestSameAddress(t *testing.T) {
	dir := t.TempDir()
	env := func(s *Server) string { return strings.Join(s.Env(s.Vault("aws-vault exec work")), " ") }
	a, err := NewServer(dir, func() {})
	if err != nil {
		t.Fatal(err)
	}
	a.Vault("aws-vault exec other") // the order doesn't matter
	was := env(a)
	b, err := NewServer(dir, func() {})
	if err != nil {
		t.Fatal(err)
	}
	if env(b) == was {
		t.Error("two at one address")
	}
	b.Stop()
	c, err := NewServer(dir, func() {})
	if err != nil {
		t.Fatal(err)
	}
	if env(c) != env(b) {
		t.Errorf("%s, and before %s", env(c), env(b))
	}
	if st, err := os.Stat(filepath.Join(dir, "aws-address.json")); err != nil || st.Mode().Perm() != 0o600 {
		t.Error("others can read it", err)
	}
}

// They come at any moment while it finds out that it needs them.
func TestComesMeanwhile(t *testing.T) {
	k := setup(t)
	k.write("touched", "")
	k.write("pass", "open sesame") // else no new session is needed
	for i := range 12 {
		k.v.update(func() { k.v.creds, k.v.st, k.v.pass, k.v.asked, k.v.away = nil, Status{}, "", false, false })
		k.s.SetPresent(false)
		k.v.Want()
		time.Sleep(time.Duration(i) * 2 * time.Millisecond)
		k.s.SetPresent(true)
		k.until("asking", func(s Status) bool { return s.State == Asking })
		k.v.Dismiss()
		k.until("idle", func(s Status) bool { return s.State == Idle })
		k.v.mu.Lock()
		over := k.v.finished
		k.v.mu.Unlock()
		if over != nil {
			<-over
		}
	}
}

// What a closed session left running gets what there is, but the user isn't asked for it.
func TestUnused(t *testing.T) {
	k := setup(t)
	k.write("touched", "")
	k.s.SetPresent(true)
	k.s.AskOnlyIf(func(string) bool { return false })
	if code, _ := k.request(""); code != 503 || k.calls() != 0 || k.v.Status().Wanted {
		t.Error(code, k.calls(), k.v.Status())
	}
	k.v.update(func() { k.v.creds = &Credentials{AccessKeyId: "AK", Expiration: time.Now().Add(time.Minute)} })
	if code, got := k.request(""); code != 200 || got["AccessKeyId"] != "AK" || k.calls() != 0 {
		t.Error(code, got, k.calls())
	}
	k.v.update(func() { k.v.creds = nil })
	k.s.AskOnlyIf(func(id string) bool { return k.s.ByID(id) == k.v })
	if code, _ := k.request(""); code != 200 || k.calls() != 1 {
		t.Error(code, k.calls())
	}
}

// Missed once, it isn't asked for again by itself: not by a request, a session that starts or the user
// coming back. A session that lasts, or the user, gets it going again.
func TestAsksOnce(t *testing.T) {
	k := setup(t)
	k.s.SetPresent(true)
	k.request("")
	later := func() { k.v.update(func() { k.v.failed = time.Now().Add(-time.Hour) }) }
	idle := func() {
		k.until("at rest", func(Status) bool { k.v.mu.Lock(); defer k.v.mu.Unlock(); return k.v.finished == nil })
	}
	nags := func(what string, state State) {
		t.Helper()
		later()
		if code, _ := k.request(""); code != 503 {
			t.Error(what, code)
		}
		k.v.Want()
		k.s.SetPresent(false)
		k.s.SetPresent(true)
		time.Sleep(100 * time.Millisecond)
		idle()
		if st := k.v.Status(); k.calls() != 1 || st.State != state || st.Wanted != (state == Locked) {
			t.Errorf("%s: %d calls, %+v", what, k.calls(), st)
		}
	}
	nags("missed", Locked)
	k.v.Dismiss()
	nags("dismissed", Idle)
	if !k.v.Drop() || k.v.Drop() {
		t.Error("dropped not once")
	}
	nags("another session", Locked) // it shows, and waits for a click
	later()
	k.write("touched", "")
	k.v.Unlock()
	k.until("ready", func(s Status) bool { return s.Ready && s.State == Idle })
	// Once it has run out, it is asked for again.
	k.v.update(func() { k.v.creds = nil })
	os.Remove(filepath.Join(k.dir, "list"))
	if code, _ := k.request(""); code != 200 || k.calls() != 3 {
		t.Error(code, k.calls())
	}
	// Unlocked elsewhere, such as in a terminal, it needs no user.
	os.Rename(filepath.Join(k.dir, "list"), filepath.Join(k.dir, "list.kept"))
	os.Remove(filepath.Join(k.dir, "touched"))
	k.v.update(func() { k.v.creds, k.v.asked = nil, true })
	os.Rename(filepath.Join(k.dir, "list.kept"), filepath.Join(k.dir, "list"))
	if code, _ := k.request(""); code != 200 {
		t.Error(code)
	}
}
