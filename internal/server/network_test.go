package server

import (
	"bufio"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// onNetwork gives a server like setUp's that other devices can connect to, on a free port.
func onNetwork(t *testing.T) (f *fake, path string, s *Server) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	f, path = setUp(t)
	s = lastServer
	s.net.set.Port = freePort(t)
	return f, path, s
}

var lastPort atomic.Int32

// freePort is one that nothing uses, and that the system gives to no outgoing connection before the
// test does (those are from 32768 on). Each process of tests looks elsewhere.
func freePort(t *testing.T) int {
	t.Helper()
	for range 200 {
		port := 20000 + (os.Getpid()*97+int(lastPort.Add(1)))%12000
		if l, err := net.Listen("tcp", fmt.Sprint(":", port)); err == nil {
			l.Close()
			return port
		}
	}
	t.Fatal("no port is free")
	return 0
}

func local(t *testing.T, path string) *Client {
	t.Helper()
	c, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	k, err := Connect(c, func(*Update, *Overview) {}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(k.Close)
	return k
}

func ask(t *testing.T, k *Client, c Call) *Reply {
	t.Helper()
	r, err := k.Call(c)
	if err != nil {
		t.Fatalf("%s: %v", c.Do, err)
	}
	return r
}

// newLink is a pairing link that leads to this computer by its own address only.
func newLink(t *testing.T, k *Client) Link {
	t.Helper()
	l, err := ParseLink(ask(t, k, Call{Do: "pair"}).Link)
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(l.Addrs[0])
	l.Addrs = []string{"127.0.0.1:" + port}
	return l
}

func TestPairing(t *testing.T) {
	f, path, s := onNetwork(t)
	app := local(t, path)
	if n := ask(t, app, Call{Do: "network"}).Network; n.On || n.Error != "" {
		t.Errorf("on by itself: %+v", n)
	}
	if _, err := app.Call(Call{Do: "pair"}); err == nil {
		t.Error("a link while it is off")
	}
	if n := ask(t, app, Call{Do: "network", Text: "on"}).Network; !n.On || n.Error != "" {
		t.Fatalf("%+v", n)
	}
	l := newLink(t, app)
	r, err := Pair(l, " My\n phone ")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Pair(l, "another"); err == nil || !strings.Contains(err.Error(), "used already") {
		t.Errorf("a code was used twice: %v", err)
	}

	// It sees the session, and what it sends gets to Claude.
	d := &device{lost: make(chan struct{})}
	d.Client, err = r.Connect(func(u *Update, _ *Overview) {
		d.mu.Lock()
		defer d.mu.Unlock()
		if u != nil {
			d.copy.Apply(u)
		}
	}, func() { close(d.lost) })
	if err != nil {
		t.Fatal(err)
	}
	d.must(t, Call{Do: "watch"})
	d.must(t, Call{Do: "prompt", Prompt: &Prompt{Key: "1", Text: "from the phone"}})
	shows(t, "> from the phone", d)
	eventually(t, "Claude has it", func() bool { return f.got("from the phone", `"type":"user"`) == 1 })

	n := ask(t, app, Call{Do: "network"}).Network
	if len(n.Devices) != 1 || n.Devices[0].Name != "My phone" || !n.Devices[0].Here || n.Devices[0].Hash != "" {
		t.Errorf("%+v", n.Devices)
	}
	kept, _ := os.ReadFile(filepath.Join(s.net.dir, "network.json"))
	if !strings.Contains(string(kept), "My phone") || strings.Contains(string(kept), r.Token) {
		t.Errorf("kept: %s", kept)
	}
	for _, name := range []string{"network.json", "certificate.pem"} {
		if st, err := os.Stat(filepath.Join(s.net.dir, name)); err != nil || st.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v", name, st, err)
		}
	}

	// Removed, its connection ends, and it can't come back.
	ask(t, app, Call{Do: "unpair", Text: r.Device})
	select {
	case <-d.lost:
	case <-time.After(3 * time.Second):
		t.Error("a removed device is still connected")
	}
	if _, err := r.Connect(nil, func() {}); err == nil || !strings.Contains(err.Error(), "not paired") {
		t.Errorf("a removed device came back: %v", err)
	}
}

func TestDeviceMayNot(t *testing.T) {
	f, path, s := onNetwork(t)
	app := local(t, path)
	ask(t, app, Call{Do: "network", Text: "on"})
	r, err := Pair(newLink(t, app), "phone")
	if err != nil {
		t.Fatal(err)
	}
	k, err := r.Connect(func(*Update, *Overview) {}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	for _, do := range []string{"retire", "network", "pair", "unpair"} {
		if _, err := k.Call(Call{Do: do}); err == nil || !strings.Contains(err.Error(), "computer itself") {
			t.Errorf("%s: %v", do, err)
		}
	}
	// Of how claude is started, a device says only what is harmless; the rest stays as the app said.
	ask(t, app, Call{Do: "start", Key: id, Setup: &Setup{Cwd: t.TempDir(), Env: []string{"FROM=app"}}})
	eventually(t, "claude runs", func() bool { return len(f.starts()) == 1 })
	ask(t, k, Call{Do: "reload", Key: id, Now: true, Setup: &Setup{Cwd: "/", Env: []string{"FROM=phone"}}})
	eventually(t, "claude runs again", func() bool { return len(f.starts()) == 2 })
	if o := f.starts()[1]; !slices.Contains(o.Env, "FROM=app") || slices.Contains(o.Env, "FROM=phone") || o.Cwd != "/" {
		t.Errorf("%+v", o)
	}
	const other = "11111111-2222-3333-4444-666666666666"
	ask(t, k, Call{Do: "open", Open: &Open{ID: other, Setup: Setup{Cwd: t.TempDir(), Env: []string{"A=b"}, MCP: "{}", Allow: []string{"Bash"}, Model: "haiku"}}})
	if o := s.find(other).setup; o.Env != nil || strings.Contains(o.MCP, "{}") || !strings.Contains(o.MCP, "CLAUDE_TERMINUS_SERVER") || o.Allow != nil || o.Model != "haiku" {
		t.Errorf("%+v", o)
	}
}

func TestStrangers(t *testing.T) {
	_, path, s := onNetwork(t)
	app := local(t, path)
	ask(t, app, Call{Do: "network", Text: "on"})
	l := newLink(t, app)
	try := func(what, want string, change func(*Link)) {
		t.Helper()
		bad := l
		change(&bad)
		if _, err := Pair(bad, "x"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", what, err)
		}
	}
	try("a wrong code", "used already", func(l *Link) { l.Code = secret(16) })
	try("another certificate", "Another server", func(l *Link) { l.Fingerprint = fingerprint([]byte("x")) })
	s.net.mu.Lock()
	s.net.until = time.Now().Add(-time.Second)
	s.net.mu.Unlock()
	try("an old code", "too old", func(*Link) {})
	l = newLink(t, app)
	r, err := Pair(l, "phone")
	if err != nil {
		t.Fatal(err)
	}
	wrong := *r
	wrong.Token = secret(32)
	if _, err := wrong.Connect(nil, func() {}); err == nil {
		t.Error("a wrong token")
	}

	// Whatever comes instead of a hello gets no answer about the sessions.
	for _, line := range []string{`{"id":1,"do":"follow"}`, fmt.Sprintf(`{"id":1,"do":"hello","protocol":%d}`, Protocol),
		"GET / HTTP/1.1", strings.Repeat("x", maxGreeting+10)} {
		c, err := tls.Dial("tcp", l.Addrs[0], &tls.Config{InsecureSkipVerify: true})
		if err != nil {
			t.Fatal(err)
		}
		c.Write([]byte(line + "\n"))
		c.SetReadDeadline(time.Now().Add(3 * time.Second))
		buf := make([]byte, 4000)
		n, _ := c.Read(buf)
		if got := string(buf[:n]); strings.Contains(got, "sessions") || strings.Contains(got, `"build"`) {
			t.Errorf("%.40s: %s", line, got)
		}
		if _, err := c.Read(buf); err == nil || strings.Contains(err.Error(), "timeout") {
			t.Errorf("%.40s: the connection stays: %v", line, err)
		}
		c.Close()
	}
	if c, err := tls.Dial("tcp", l.Addrs[0], &tls.Config{InsecureSkipVerify: true, MaxVersion: tls.VersionTLS12}); err == nil {
		c.Close()
		t.Error("an older TLS")
	}
	eventually(t, "strangers' places are free again", func() bool { return len(s.net.strange) == 0 })
}

// A server that starts again is the same one to its devices; turned off, it is gone.
func TestNetworkAgain(t *testing.T) {
	_, path, s := onNetwork(t)
	app := local(t, path)
	ask(t, app, Call{Do: "network", Text: "on"})
	r, err := Pair(newLink(t, app), "phone")
	if err != nil {
		t.Fatal(err)
	}
	next := New()
	next.start = s.start
	next.net.open() // while the one before still has the port
	if n := next.net.state(); n.Error == "" {
		t.Errorf("two servers on one port: %+v", n)
	}
	s.net.close()
	eventually(t, "the next one listens", func() bool { return next.net.state().Error == "" })
	defer next.net.close()
	lost := make(chan struct{})
	if _, err := r.Connect(func(*Update, *Overview) {}, func() { close(lost) }); err != nil {
		t.Fatal(err)
	}
	if err := next.net.turn(false); err != nil {
		t.Fatal(err)
	}
	select {
	case <-lost:
	case <-time.After(3 * time.Second):
		t.Error("turned off, a device is still connected")
	}
	if _, err := r.Connect(nil, func() {}); err == nil {
		t.Error("turned off, a device connects")
	}
	if n := New().net.state(); n.On || len(n.Devices) != 1 {
		t.Errorf("%+v", n)
	}
}

func TestNearby(t *testing.T) {
	for ip, want := range map[string]bool{"192.168.1.7": true, "10.0.0.9": true, "127.0.0.1": true, "::1": true, "fe80::1": true,
		"fd00::7": true, "::ffff:192.168.1.7": true, "8.8.8.8": false, "2001:4860:4860::8888": false, "::ffff:8.8.8.8": false} {
		if got := nearby(&net.TCPAddr{IP: net.ParseIP(ip), Port: 1}); got != want {
			t.Errorf("%s: %v", ip, got)
		}
	}
}

func TestLink(t *testing.T) {
	l := Link{Addrs: []string{"192.168.1.7:1", "Some-Mac.local:1"}, Fingerprint: "f-_", Code: "c", Name: "Ann & Bob’s"}
	if got, err := ParseLink(l.String()); err != nil || fmt.Sprint(got) != fmt.Sprint(l) {
		t.Errorf("%+v %v", got, err)
	}
	for _, s := range []string{"", "https://example.com", "terminus://pair", "terminus://pair?a=1:1&f=x", "terminus://other?a=1&f=1&c=1"} {
		if _, err := ParseLink(s); err == nil {
			t.Error(s)
		}
	}
	if a := addresses("host", 5); !slices.Contains(a, "host.local:5") || len(a) > 6 {
		t.Error(a)
	}
}

// Turned on while an older server runs, it is kept for the next one.
func TestTurnLater(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if SavedNetwork().On {
		t.Error("on by itself")
	}
	if err := TurnLater(true); err != nil {
		t.Fatal(err)
	}
	if !SavedNetwork().On || !New().net.set.On {
		t.Error("not kept")
	}
	if err := TurnLater(false); err != nil || SavedNetwork().On {
		t.Error("still on", err)
	}
	if !Older("5-1", "10-1") || Older("10-1", "5-1") || Older("5-1", "5-2") || Older("", "5-1") {
		t.Error("older")
	}
}

// A server makes way while an app shows its sessions, but not while Claude works.
func TestRetireWatched(t *testing.T) {
	f, path := setUp(t)
	d := &device{}
	d.connect(t, path)
	d.must(t, Call{Do: "prompt", Prompt: &Prompt{Key: "1", Text: "hi"}})
	if _, err := d.Call(Call{Do: "retire", Now: true}); err == nil {
		t.Error("it went while Claude worked")
	}
	f.says(t, `{"type":"result","subtype":"success"}`)
	eventually(t, "Claude is idle", func() bool { return d.state() == "idle" })
	if _, err := d.Call(Call{Do: "retire"}); err == nil {
		t.Error("it went while an app showed a session")
	}
	if _, err := d.Call(Call{Do: "retire", Now: true}); err != nil {
		t.Error(err)
	}
}

func TestAnotherComputer(t *testing.T) {
	_, path, s := onNetwork(t)
	app := local(t, path)
	ask(t, app, Call{Do: "network", Text: "on"})
	r, err := Pair(newLink(t, app), "laptop")
	if err != nil {
		t.Fatal(err)
	}
	lost := make(chan struct{}, 1)
	k, err := r.Connect(func(*Update, *Overview) {}, func() { lost <- struct{}{} })
	if err != nil {
		t.Fatal(err)
	}
	ask(t, k, Call{Do: "ping"})
	if c := ask(t, k, Call{Do: "computer"}).Computer; c == nil || c.Name == "" || c.Home == "" {
		t.Errorf("%+v", c)
	}
	ask(t, k, Call{Do: "running"})
	if r := ask(t, k, Call{Do: "end", Pid: os.Getpid(), Text: id}); r.Stays { // not a session: nothing happens
		t.Error("it stays")
	}
	go k.check(time.Millisecond, time.Second)
	time.Sleep(20 * time.Millisecond)
	ask(t, k, Call{Do: "ping"})

	// Once it leaves, it is not known any more: that is no lost connection.
	ask(t, k, Call{Do: "leave"})
	k.Close()
	<-lost
	if n := ask(t, app, Call{Do: "network"}).Network; len(n.Devices) != 0 {
		t.Errorf("%+v", n.Devices)
	}
	if _, err := r.Connect(func(*Update, *Overview) {}, func() { lost <- struct{}{} }); err == nil {
		t.Error("it still connects")
	}
	select {
	case <-lost:
		t.Error("lost before it was made")
	case <-time.After(50 * time.Millisecond):
	}
	if s.find(id) == nil {
		t.Error("its session went")
	}
}

// TestSilence: a server that says nothing any more is given up.
func TestSilence(t *testing.T) {
	near, far := net.Pipe()
	go func() { // it greets, and falls silent
		in := bufio.NewReader(far)
		in.ReadBytes('\n')
		far.Write([]byte("{\"id\":1,\"protocol\":1}\n"))
		io.Copy(io.Discard, in)
	}()
	lost := make(chan struct{})
	k, err := Connect(near, func(*Update, *Overview) {}, func() { close(lost) })
	if err != nil {
		t.Fatal(err)
	}
	go k.check(time.Millisecond, 20*time.Millisecond)
	select {
	case <-lost:
	case <-time.After(3 * time.Second):
		t.Error("it still waits")
	}
}
