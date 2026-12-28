package server

import (
	"sync/atomic"
	"testing"
	"time"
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
	build.Store("")
	still("the file is not there")
	build.Store("2-2")
	still("a session works")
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
