package server

import (
	"bufio"
	"crypto/tls"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"
)

// neighbours are two computers that find each other: desk, which others can connect to, and laptop.
func neighbours(t *testing.T) (desk, laptop *station, onDesk, onLaptop *Client) {
	t.Helper()
	desk, laptop = stationAt(t), stationAt(t)
	freePort := func() *net.UDPAddr {
		free, err := net.ListenPacket("udp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer free.Close()
		return free.LocalAddr().(*net.UDPAddr)
	}
	at := freePort()
	desk.net.findPort = at.Port
	laptop.net.findPort = 0 // the same computer: the port is taken
	laptop.net.everybody = func(int) []net.Addr { return []net.Addr{at} }
	onLaptop = laptop.enter(t)
	onDesk = desk.enter(t)
	ask(t, onDesk, Call{Do: "network", Text: "on"})
	for range 5 { // another program can take a free port before desk does
		desk.net.mu.Lock()
		if desk.net.radio == nil {
			*at = *freePort()
			desk.net.findPort = at.Port
			desk.net.hear()
		}
		desk.net.mu.Unlock()
	}
	t.Cleanup(func() { desk.net.close(); laptop.net.close() })
	return
}

func found(t *testing.T, k *Client, now bool) []Found {
	t.Helper()
	return ask(t, k, Call{Do: "find-main", Now: now}).Found
}

func joinNotice(s *station) *Notice {
	for _, n := range s.notices.list().All {
		if n.Kind == "join" {
			return &n
		}
	}
	return nil
}

func TestJoin(t *testing.T) {
	desk, laptop, onDesk, onLaptop := neighbours(t)
	all := found(t, onLaptop, false)
	if len(all) != 1 || all[0].Name != deviceName(hostName()) || laptop.net.state().On {
		t.Fatalf("%+v", all)
	}
	if _, err := onLaptop.Call(Call{Do: "join", Text: "another"}); err == nil {
		t.Error("joined one that was not found")
	}
	code := ask(t, onLaptop, Call{Do: "join", Text: all[0].ID}).Text
	eventually(t, "desk says so", func() bool { return joinNotice(desk) != nil })
	n, asks := joinNotice(desk), ask(t, onDesk, Call{Do: "joins"}).Joins
	if len(code) != 7 || strings.Contains(n.Body, code) || len(asks) != 1 || asks[0].ID != n.Request {
		t.Fatalf("code %q, notice %+v, %+v", code, n, asks)
	}
	if _, err := onLaptop.Call(Call{Do: "join-done"}); err == nil {
		t.Error("done before it was allowed")
	}
	ask(t, onLaptop, Call{Do: "join-stop"})
	eventually(t, "it is taken back", func() bool { return joinNotice(desk) == nil })
	if _, err := onDesk.Call(Call{Do: "join-allow", Text: n.Request, Code: code, Now: true}); err == nil {
		t.Error("allowed one that is gone")
	}

	var again string
	eventually(t, "it asks again", func() bool {
		r, err := onLaptop.Call(Call{Do: "join", Text: all[0].ID})
		if err == nil {
			again = r.Text
		}
		return err == nil
	})
	if again == code {
		t.Error("the same code")
	}
	eventually(t, "desk says so", func() bool { return joinNotice(desk) != nil })
	id := joinNotice(desk).Request
	for _, wrong := range []string{"", code} {
		if _, err := onDesk.Call(Call{Do: "join-allow", Text: id, Code: wrong, Now: true}); err == nil {
			t.Errorf("allowed with the code %q", wrong)
		}
	}
	back := ask(t, onDesk, Call{Do: "join-allow", Text: id, Code: strings.ReplaceAll(again, " ", ""), Now: true}).Text
	ask(t, onLaptop, Call{Do: "join-wait"})
	if laptop.net.state().On || len(desk.others.direct()) > 0 {
		t.Error("connected before the codes were compared")
	}
	if _, err := onLaptop.Call(Call{Do: "join-done", Code: again}); err == nil || back == again {
		t.Error("its own code will do")
	}
	ask(t, onLaptop, Call{Do: "join-done", Code: back})
	if len(desk.others.direct()) != 1 || len(laptop.net.state().Devices) != 1 || joinNotice(desk) != nil {
		t.Errorf("%+v %+v", desk.others.direct(), laptop.net.state())
	}
	done := make(chan struct{})
	defer close(done)
	go desk.serveLists(20*time.Millisecond, done)
	eventually(t, "desk is the main server", func() bool { return laptop.main.onlyRuns() })
	// The two know each other by their keys: the token alone, or with another key, is nothing.
	desk.others.mu.Lock()
	thief := *desk.others.all[0]
	desk.others.mu.Unlock()
	if d := laptop.net.set.Devices[0]; d.Key != desk.net.beacon().ID {
		t.Errorf("desk's key is not kept: %+v", d)
	}
	other, err := certificate(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, as := range []*tls.Certificate{nil, other} {
		thief.as = as
		if k, err := thief.Connect(func(*Update, *Overview) {}, func() {}); err == nil {
			k.Close()
			t.Error("connected with a stolen token")
		}
	}
	if all := found(t, onLaptop, false); len(all) != 0 {
		t.Errorf("it would ask again: %+v", all)
	}
	if _, err := onLaptop.Call(Call{Do: "find-main", Now: true}); err == nil {
		t.Error("it can have two main servers")
	}
	if b := laptop.net.beacon(); b == nil || b.Main == "" {
		t.Errorf("it offers itself as a main server: %+v", b)
	}
}

func TestJoinNotAllowed(t *testing.T) {
	desk, _, onDesk, onLaptop := neighbours(t)
	ask(t, onLaptop, Call{Do: "own-main", Now: true})
	if all := found(t, onLaptop, false); len(all) != 0 {
		t.Errorf("asked again: %+v", all)
	}
	all := found(t, onLaptop, true)
	if len(all) != 1 {
		t.Fatalf("%+v", all)
	}
	ask(t, onLaptop, Call{Do: "join", Text: all[0].ID})
	eventually(t, "desk says so", func() bool { return joinNotice(desk) != nil })
	ask(t, onDesk, Call{Do: "join-allow", Text: joinNotice(desk).Request})
	if _, err := onLaptop.Call(Call{Do: "join-wait"}); err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Errorf("%v", err)
	}
	if _, err := onLaptop.Call(Call{Do: "join-done", Code: "000 000"}); err == nil {
		t.Error("done though it was not allowed")
	}
	if _, err := onLaptop.Call(Call{Do: "join", Text: all[0].ID}); err == nil || !strings.Contains(err.Error(), "few minutes") {
		t.Errorf("it may ask again at once: %v", err)
	}
	ask(t, onDesk, Call{Do: "network", Text: "off"})
	if all := found(t, onLaptop, true); len(all) != 0 {
		t.Errorf("found though it is off: %+v", all)
	}
	if len(desk.others.direct()) > 0 {
		t.Error("added")
	}
}

// A stranger can't choose the code, nor have the main server use the link of another computer.
func TestJoinStranger(t *testing.T) {
	desk, _, _, onLaptop := neighbours(t)
	all := found(t, onLaptop, true)
	desk.net.mu.Lock()
	to := (&Remote{Addrs: []string{net.JoinHostPort("127.0.0.1", itoa(desk.net.set.Port))}, Fingerprint: all[0].ID})
	desk.net.mu.Unlock()
	mine, err := certificate(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	to.as = mine
	start := func(commit, nonce string) *joining {
		c, err := to.dial()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		j := &joining{c: c, in: bufio.NewReader(c)}
		j.say(Call{Do: "join", Protocol: Protocol, Join: &joinLine{Name: "x", Commit: commit}})
		if _, err := j.hear(); err != nil {
			t.Fatal(err)
		}
		j.say(Call{Do: "join", Join: &joinLine{Nonce: nonce}})
		return j
	}
	j := start(hashOf("one"), "two")
	if _, err := j.hear(); err == nil || joinNotice(desk) != nil {
		t.Errorf("a number that was changed: %v", err)
	}
	eventually(t, "it is gone", func() bool { desk.joins.mu.Lock(); defer desk.joins.mu.Unlock(); return len(desk.joins.all) == 0 })

	j = start(hashOf("one"), "one")
	eventually(t, "desk says so", func() bool { return joinNotice(desk) != nil })
	desk.joins.mu.Lock()
	code := desk.joins.all[0].code
	desk.joins.mu.Unlock()
	if _, err := desk.joins.decide(joinNotice(desk).Request, code, true, Use{}); err != nil {
		t.Fatal(err)
	}
	if r, err := j.hear(); err != nil || !r.Allowed {
		t.Fatalf("%+v %v", r, err)
	}
	j.say(Call{Do: "join", Join: &joinLine{Link: Link{Addrs: []string{"127.0.0.1:1"}, Fingerprint: "other", Code: "c"}.String()}})
	if _, err := j.hear(); err == nil || !strings.Contains(err.Error(), "another computer") {
		t.Errorf("%v", err)
	}

	// Nor try codes until one fits, nor join without a key.
	eventually(t, "it is gone", func() bool { desk.joins.mu.Lock(); defer desk.joins.mu.Unlock(); return len(desk.joins.all) == 0 })
	j = start(hashOf("one"), "one")
	eventually(t, "desk says so", func() bool { return joinNotice(desk) != nil })
	id := joinNotice(desk).Request
	for range maxTries {
		if _, err := desk.joins.decide(id, "x", true, Use{}); err == nil {
			t.Error("allowed without the code")
		}
	}
	if _, err := j.hear(); err == nil {
		t.Error("it can go on")
	}
	to.as = nil
	c, err := to.dial()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	j = &joining{c: c, in: bufio.NewReader(c)}
	j.say(Call{Do: "join", Protocol: Protocol, Join: &joinLine{Name: "x", Commit: hashOf("one")}})
	if _, err := j.hear(); err == nil || !strings.Contains(err.Error(), "who it is") {
		t.Errorf("without a key: %v", err)
	}

	// Neither may a paired device do what is the user's.
	for _, do := range []string{"join", "join-done", "join-allow", "joins", "own-main", "find-main"} {
		if (&Call{Do: do}).fromDevice() == nil {
			t.Errorf("a device may do %s", do)
		}
	}
	data, _ := json.Marshal(beacon{Terminus: Protocol, Answer: true, N: strings.Repeat("x", 32), Name: strings.Repeat("ü", 60), Main: strings.Repeat("ü", 60), ID: all[0].ID, Port: 65535})
	if len(data) > maxBeacon {
		t.Errorf("a beacon can have %d bytes", len(data))
	}
}
