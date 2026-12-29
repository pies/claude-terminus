package server

import (
	"errors"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

// The app connects also when the first tries to start a server do nothing, as while systemd still
// ends the one before.
func TestLocalAsksAgain(t *testing.T) {
	home, err := os.MkdirTemp("", "ct") // short, as a socket's path has to be
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	t.Setenv("XDG_STATE_HOME", home)
	wait, every := localWait, startEvery
	t.Cleanup(func() { localWait, startEvery = wait, every })
	localWait, startEvery = 5*time.Second, 60*time.Millisecond

	s := New()
	var l net.Listener
	t.Cleanup(func() {
		if l != nil {
			l.Close()
		}
		s.Close()
	})
	asked := 0
	start := func() (err error) {
		switch asked++; asked {
		case 1: // "it runs already"
		case 2:
			return errors.New("not now")
		case 3:
			if l, err = ListenLocal(Socket()); err == nil {
				go s.Serve(l)
			}
		}
		return err
	}
	k, err := Local("a build", start, func(*Update, *Overview) {}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	k.Close()
	if asked != 3 {
		t.Errorf("asked %d times", asked)
	}
	l.Close()

	// One that can't be started at all says so at once.
	began := time.Now()
	_, err = Local("a build", func() error { return errors.New("no program") }, func(*Update, *Overview) {}, func() {})
	if err == nil || err.Error() != "no program" || time.Since(began) > time.Second {
		t.Error(err)
	}
	localWait = 200 * time.Millisecond
	if _, err = Local("a build", func() error { return nil }, func(*Update, *Overview) {}, func() {}); err == nil || !strings.Contains(err.Error(), "did not start") {
		t.Error(err)
	}
}
