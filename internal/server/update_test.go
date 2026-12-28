package server

import (
	"sync/atomic"
	"testing"
	"time"

	"claude-terminus/internal/todo"
)

// After an update the server ends for the new version, but not under a session that works.
func TestUpdated(t *testing.T) {
	f, path, s := onNetwork(t)
	k := local(t, path)
	const id = "44444444-2222-4222-8222-222222222222"
	key := ask(t, k, Call{Do: "open", Open: &Open{ID: id, Setup: Setup{Cwd: "/"}}}).Key
	ask(t, k, Call{Do: "watch", Key: key})
	ask(t, k, Call{Do: "prompt", Key: key, Prompt: &Prompt{Text: "Hi"}})
	eventually(t, "claude starts", func() bool { return len(f.starts()) == 1 })

	var build atomic.Value
	build.Store(s.build)
	over, done := make(chan bool, 1), make(chan struct{})
	t.Cleanup(func() { close(done) })
	go func() { over <- s.updated(func() string { return build.Load().(string) }, 5*time.Millisecond, 3, done) }()
	still := func(why string) {
		t.Helper()
		select {
		case <-over:
			t.Fatal("it ended:", why)
		case <-time.After(100 * time.Millisecond):
		}
	}
	still("there is no new version")
	if s.leaving.Load() {
		t.Error("it waits for a restart without a new version")
	}
	build.Store("")
	still("the file is not there")
	build.Store("2-2")
	still("a session works")
	if !s.leaving.Load() {
		t.Error("checks could still start by themselves")
	}
	h := s.find(key)
	h.mu.Lock()
	h.s.Busy = false
	h.mu.Unlock()
	select {
	case ok := <-over:
		if !ok {
			t.Error("not for the new version")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("it goes on with the old version")
	}
	if _, err := k.Call(Call{Do: "open", Open: &Open{ID: "54444444-2222-4222-8222-222222222222", Setup: Setup{Cwd: "/"}}}); err == nil {
		t.Error("a session was opened in a server that ends")
	}
}

// While the server waits to start again, no check starts by itself; one the user asks for does.
func TestNoChecksBeforeRestart(t *testing.T) {
	withListFile(t, "- Shop\n  - Call the bank\n")
	f, _, s := onNetwork(t)
	s.startLists()
	t.Cleanup(s.lists.close)
	l := s.lists.each()[0]
	var q todo.Question
	look := func() (checks int) {
		l.ask(func() { l.look(); checks = len(l.t.State.Checks) })
		return checks
	}
	l.ask(func() {
		it := todo.Parse(l.t.Text())[0].Children[0]
		l.t.SetEvent(it.ID, time.Time{}, "the bank is open", "", "")
		q = l.t.EventCheck(it, l.t.Events()[it.ID])
	})
	s.leaving.Store(true)
	if n := look(); n != 0 {
		t.Fatal("a check started by itself")
	}
	s.leaving.Store(false)
	if n := look(); n != 1 {
		t.Fatal("no check started:", n)
	}
	eventually(t, "it runs", func() bool { return len(f.starts()) == 1 })
	s.leaving.Store(true)
	l.ask(func() { l.t.Run(q) })
	eventually(t, "the one asked for runs too", func() bool { return len(f.starts()) == 2 })
}
