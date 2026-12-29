package server

import (
	"errors"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

type told struct {
	*Client
	mu  sync.Mutex
	all []Notice
}

func (d *told) news(u *Update, _ *Overview) {
	if u != nil && u.Notices != nil {
		d.mu.Lock()
		defer d.mu.Unlock()
		d.all = u.Notices.All
	}
}

func (d *told) text() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []string
	for _, n := range d.all {
		s := n.Kind + ": " + strings.ReplaceAll(n.Body, "\n", " / ")
		if n.Request != "" {
			s += " (" + n.Request + ")"
		}
		out = append(out, s)
	}
	return strings.Join(out, "; ")
}

func (d *told) says(t *testing.T, want string) {
	t.Helper()
	for range 600 {
		if d.text() == want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("it says %q, not %q", d.text(), want)
}

func newTold(t *testing.T, path string) *told {
	d := &told{}
	c, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	if d.Client, err = Connect(c, d.news, func() {}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	return d
}

func TestNotices(t *testing.T) {
	f, path, s := onNetwork(t)
	const id = "44444444-2222-4222-8222-222222222222"
	app := newTold(t, path)
	key := ask(t, app.Client, Call{Do: "open", Open: &Open{ID: id, Setup: Setup{Cwd: "/"}}}).Key

	// Without an app that shows them, the desktop does, and what is chosen there counts.
	shows := make(chan Notice, 9)
	choose := make(chan string)
	over := make(chan struct{})
	t.Cleanup(func() { close(over) })
	go s.showWith(func(n Notice, gone <-chan struct{}, shown func()) (string, string, error) {
		shown()
		shows <- n
		select {
		case c := <-choose:
			return c, "", nil
		case <-gone:
			return "", "", errors.New("gone")
		}
	}, time.Millisecond, over)
	ask(t, app.Client, Call{Do: "prompt", Key: key, Prompt: &Prompt{Text: "Hi"}})
	eventually(t, "claude starts", func() bool { return len(f.starts()) == 1 })
	request := func(id string) {
		f.says(t, `{"type":"control_request","request_id":"`+id+`","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"ls"}}}`)
	}
	request("p1")
	if n := <-shows; n.Kind != "waiting" || n.Request != "p1" || n.Session != id || !n.Urgent {
		t.Errorf("%+v", n)
	}
	choose <- "allow"
	eventually(t, "it was allowed", func() bool { return f.got("p1", "allow") == 1 })
	eventually(t, "nothing is left", func() bool { return len(s.notices.list().All) == 0 })

	// From now on the app does.
	ask(t, app.Client, Call{Do: "notices"})
	phone := newTold(t, path)
	ask(t, phone.Client, Call{Do: "notices"})
	request("p2")
	app.says(t, "waiting: Needs your permission to use Bash / Bash: ls (p2)")
	phone.says(t, app.text())
	ask(t, phone.Client, Call{Do: "allow", Key: key, Request: "p2"})
	app.says(t, "")
	f.says(t, `{"type":"assistant","message":{"id":"m1","content":[{"type":"text","text":"# Done\n\nIt works.\n\n- one\n- two"}]}}`)
	f.says(t, `{"type":"result","subtype":"success"}`)
	eventually(t, "it is news", func() bool { return strings.HasPrefix(app.text(), "finished: Done") })
	select {
	case n := <-shows:
		t.Errorf("the desktop shows it too: %+v", n)
	case <-time.After(50 * time.Millisecond):
	}

	// Whoever looks at it knows, on every device; also while they still look.
	ask(t, phone.Client, Call{Do: "present", Now: true, Text: id})
	app.says(t, "")
	ask(t, app.Client, Call{Do: "prompt", Key: key, Prompt: &Prompt{Text: "More"}})
	request("p3")
	eventually(t, "it waits", func() bool { h := s.find(key); h.mu.Lock(); defer h.mu.Unlock(); return len(h.s.Pending) == 1 })
	if app.text() != "" {
		t.Error(app.text())
	}
	ask(t, phone.Client, Call{Do: "present"})
	ask(t, app.Client, Call{Do: "deny", Key: key, Request: "p3"})
	request("p4")
	app.says(t, "waiting: Needs your permission to use Bash / Bash: ls (p4)")
	ask(t, app.Client, Call{Do: "close", Key: key})
	app.says(t, "")
}

func TestNoticesFromAfar(t *testing.T) {
	n := newNotices()
	n.set("event/a", &Notice{Kind: "event", Title: "Here"})
	there := &Notices{All: []Notice{{ID: "session/1", Title: "There"}, {ID: "x/session/2", Computer: "x"}}}
	n.from(1, "attic", there)
	n.shown("attic/session/1")
	n.from(1, "attic", there)
	all := n.list().All
	if len(all) != 2 || all[0].ID != "attic/session/1" || all[0].Computer != "attic" || !all[0].Shown || all[1].Shown {
		t.Errorf("%+v", all)
	}
	n.from(1, "attic", nil)
	if all := n.list().All; len(all) != 1 {
		t.Errorf("%+v", all)
	}
}

// Each device shows the notices of the sessions that were used on it.
func TestNoticesGoWhereItWasUsed(t *testing.T) {
	_, path, s := onNetwork(t)
	const id = "55555555-2222-4222-8222-222222222222"
	key := ask(t, local(t, path), Call{Do: "open", Open: &Open{ID: id, Setup: Setup{Cwd: "/"}}}).Key
	h := s.find(key)
	away := func() bool {
		h.mu.Lock()
		h.last = &Notice{Kind: "finished", Body: "Done"}
		h.tell()
		h.mu.Unlock()
		all := s.notices.list().All
		return len(all) == 1 && all[0].Away
	}
	if away() {
		t.Error("nobody used it: it is this computer's")
	}
	h.usedBy(&Call{Do: "start"}, true)
	if away() {
		t.Error("that was the app, not the user")
	}
	h.usedBy(&Call{Do: "prompt"}, true)
	if !away() {
		t.Error("only the phone used it")
	}
	h.usedBy(&Call{Do: "prompt"}, false)
	if away() {
		t.Error("both used it")
	}
}
