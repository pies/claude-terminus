package server

import (
	"net"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// station is a computer: its server, with a state folder of its own.
type station struct {
	*Server
	f    *fake
	path string
	dir  string
}

// stationAt makes one. The state folder is the process's: enter switches to a station's.
func stationAt(t *testing.T) *station {
	f, path, s := onNetwork(t)
	return &station{s, f, path, stateDir()}
}

func stateDir() string { return filepath.Dir(filepath.Dir(networkDir())) }

func (s *station) enter(t *testing.T) *Client {
	t.Setenv("XDG_STATE_HOME", s.dir)
	return local(t, s.path)
}

func (s *station) link(t *testing.T) string {
	k := s.enter(t)
	ask(t, k, Call{Do: "network", Text: "on"})
	return newLink(t, k).String()
}

func via(s *station, way []string, news func(*Update, *Overview), lost func()) (*Client, error) {
	c, err := net.Dial("unix", s.path)
	if err != nil {
		return nil, err
	}
	return kept(c, Call{To: way}, 5*time.Second, news, lost)
}

func TestMainServer(t *testing.T) {
	attic, desk, laptop := stationAt(t), stationAt(t), stationAt(t)
	atticLink := attic.link(t)
	k := desk.enter(t)
	if all := ask(t, k, Call{Do: "add-computer", Text: atticLink}).Computers; len(all) != 1 || len(all[0].Way) != 1 {
		t.Fatalf("%+v", all)
	}
	deskLink := desk.link(t)
	if _, err := desk.enter(t).Call(Call{Do: "add-computer", Text: deskLink}); err == nil || !strings.Contains(err.Error(), "itself") {
		t.Errorf("paired with itself: %v", err)
	}
	k = laptop.enter(t)
	ask(t, k, Call{Do: "add-computer", Text: deskLink})
	var all []Known
	laptop.others.mu.Lock()
	laptop.others.asked = time.Time{}
	laptop.others.mu.Unlock()
	eventually(t, "the laptop knows both", func() bool {
		all = ask(t, k, Call{Do: "computers"}).Computers
		return len(all) == 2
	})
	if all[1].Via != all[0].Name || !slices.Equal(all[1].Way, []string{all[0].ID, all[1].ID}) || all[1].Name == all[0].Name {
		t.Errorf("%+v", all)
	}
	if saved := SavedComputers(); len(saved) != 2 {
		t.Errorf("saved: %+v", saved)
	}

	// From the laptop through the desk to the attic: a prompt there, and what comes of it back.
	d := &device{lost: make(chan struct{})}
	var err error
	d.Client, err = via(laptop, all[1].Way, func(u *Update, _ *Overview) {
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
	d.must(t, Call{Do: "prompt", Prompt: &Prompt{Key: "1", Text: strings.Repeat("from the laptop ", 5000)}})
	eventually(t, "it is in the attic", func() bool { return attic.f.got("from the laptop", `"type":"user"`) == 1 })
	shows(t, "> "+strings.Repeat("from the laptop ", 5000), d)
	if desk.f.got("from the laptop") != 0 || laptop.f.got("from the laptop") != 0 {
		t.Error("it is elsewhere too")
	}
	// It is a device there, whatever it is here.
	if _, err := d.Call(Call{Do: "pair"}); err == nil {
		t.Error("it could pair others there")
	}

	// Who is removed from the main server has lost what is behind it.
	k = desk.enter(t)
	n := ask(t, k, Call{Do: "network"}).Network
	ask(t, k, Call{Do: "unpair", Text: n.Devices[0].ID})
	select {
	case <-d.lost:
	case <-time.After(3 * time.Second):
		t.Fatal("still connected")
	}
	if _, err := via(laptop, all[1].Way, func(*Update, *Overview) {}, func() {}); err == nil || !strings.Contains(err.Error(), "not paired") {
		t.Errorf("connected again: %v", err)
	}

	// The desk forgets the attic, and the attic the desk.
	ask(t, k, Call{Do: "forget-computer", Text: all[1].ID})
	if _, err := via(desk, all[1].Way[1:], func(*Update, *Overview) {}, func() {}); err == nil {
		t.Error("it is still passed on")
	}
	eventually(t, "the attic forgot", func() bool { return len(attic.net.state().Devices) == 0 })
}

func TestOldHub(t *testing.T) {
	near, far := net.Pipe()
	go func() { // a server that doesn't know of passing on would show its own sessions
		far.Read(make([]byte, 4096))
		far.Write([]byte("{\"id\":1,\"protocol\":1}\n"))
	}()
	if _, err := kept(near, Call{To: []string{"x"}}, time.Second, func(*Update, *Overview) {}, func() {}); err != ErrOldHub {
		t.Error(err)
	}
}
