package server

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"terminus/internal/todo"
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

// A session's notices come on the device where the user last did something in it.
func TestNoticesHaveAFocus(t *testing.T) {
	_, path, s := onNetwork(t)
	const id = "55555555-2222-4222-8222-222222222222"
	k := local(t, path)
	key := ask(t, k, Call{Do: "open", Open: &Open{ID: id, Setup: Setup{Cwd: "/"}}}).Key
	h := s.find(key)
	is := func(want string) {
		t.Helper()
		h.mu.Lock()
		h.last = &Notice{Kind: "finished", Body: "Done"}
		h.tell()
		focus := h.state().Focus
		h.mu.Unlock()
		if all := s.notices.list().All; len(all) != 1 || all[0].Focus != want || focus != want {
			t.Errorf("%+v, %q, not on %q", all, focus, want)
		}
	}
	is("")
	ask(t, k, Call{Do: "start", Key: key, From: "phone"})
	is("") // that was the app, not the user
	ask(t, k, Call{Do: "mode", Key: key, Text: "plan", From: "phone"})
	is("phone")
	ask(t, k, Call{Do: "mode", Key: key, Text: "default"})
	is(ThisDevice())
}

func TestNoticesAreDismissed(t *testing.T) {
	n := newNotices()
	n.set("session/1", &Notice{Kind: "finished", Title: "One", Session: "1"})
	n.set("event/l/a", &Notice{Kind: "event", Title: "A", List: "l", Task: "a"})
	n.set("join/x", &Notice{Kind: "join", Title: "x wants to join"})
	there := &Notices{All: []Notice{{ID: "session/2", Title: "There", At: time.Now()}}}
	n.from(1, "attic", there)
	ids := func() string {
		var out []string
		for _, o := range n.list().All {
			out = append(out, o.ID)
		}
		slices.Sort(out)
		return strings.Join(out, " ")
	}
	is := func(want string) {
		t.Helper()
		if ids() != want {
			t.Errorf("%q, not %q", ids(), want)
		}
	}
	n.dismissed("session/1")
	n.set("session/1", &Notice{Kind: "finished", Title: "One", Session: "1"}) // the same
	is("attic/session/2 event/l/a join/x")
	n.dismissed("attic/session/2")
	n.from(1, "attic", there)
	is("event/l/a join/x")
	n.from(1, "attic", &Notices{All: []Notice{{ID: "session/2", Title: "Something else", At: time.Now()}}})
	is("attic/session/2 event/l/a join/x")
	n.from(1, "attic", &Notices{})
	n.from(1, "attic", there) // once more
	is("attic/session/2 event/l/a join/x")
	n.dismissed("")
	is("join/x") // which waits for an answer
	n.set("session/1", &Notice{Kind: "failed", Title: "One", Session: "1"})
	is("join/x session/1")
}

func TestTaskNoticesOutliveTheServer(t *testing.T) {
	file := filepath.Join(t.TempDir(), "notices.json")
	n := newNotices()
	n.keepIn(file)
	n.set("session/1", &Notice{Kind: "finished", Session: "1"})
	for _, task := range []string{"a", "b", "c"} {
		n.set("event/l/"+task, &Notice{Kind: "event", List: "l", Task: task})
	}
	n.shown("event/l/a")
	n.dismissed("event/l/c")

	n = newNotices()
	n.keepIn(file)
	if all := n.list().All; len(all) != 2 || all[0].Task != "a" || !all[0].Shown || all[1].Shown {
		t.Fatalf("%+v", all)
	}
	n.settle("other", func(string) bool { return false })
	n.settle("l", func(task string) bool { return task == "a" })
	if all := n.list().All; len(all) != 1 || all[0].Task != "a" {
		t.Fatalf("%+v", all)
	}
	n.all[0].At = time.Now().Add(-eventFresh - time.Hour)
	n.expire()
	if all := n.list().All; len(all) != 0 {
		t.Fatalf("%+v", all)
	}
	if data, _ := os.ReadFile(file); !strings.HasPrefix(string(data), `{"events":[],"past":[{`) {
		t.Errorf("%s", data)
	}
	// The history has them all, also after a restart.
	n = newNotices()
	n.keepIn(file)
	past := n.history()
	if len(past) != 4 || past[0].Task != "c" || past[3].Session != "1" || slices.ContainsFunc(past, func(o Notice) bool { return !o.Over }) {
		t.Fatalf("%+v", past)
	}
}

func TestNoticeHistory(t *testing.T) {
	n := newNotices()
	n.set("session/1", &Notice{Kind: "waiting", Body: "Needs you", Request: "p1", Session: "1"})
	n.set("session/1", &Notice{Kind: "waiting", Body: "Needs you", Request: "p1", Session: "1", Focus: "phone"}) // the same matter
	n.set("session/1", &Notice{Kind: "waiting", Body: "Needs you", Request: "p2", Session: "1"})
	n.dismissed("")
	there := &Notices{All: []Notice{{ID: "session/2", Title: "There", At: time.Now()}}}
	n.from(1, "attic", there)
	n.from(1, "attic", nil)
	n.from(1, "attic", there) // it connected again
	n.look(&conn{}, "3")
	n.set("session/3", &Notice{Kind: "finished", Session: "3"}) // they look at it: not told
	var got []string
	for _, o := range n.history() {
		got = append(got, fmt.Sprint(o.ID, " ", o.Request, " ", o.Over))
	}
	if want := []string{"attic/session/2  false", "session/1 p2 false", "session/1 p1 true"}; !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	for i := range pastMost + 5 {
		n.set("session/1", &Notice{Kind: "finished", Body: fmt.Sprint(i), Session: "1"})
	}
	if past := n.history(); len(past) != pastMost || past[0].Body != fmt.Sprint(pastMost+4) {
		t.Errorf("%d, %+v", len(past), past[0])
	}
}

// What a task waited for comes, and goes once the task is ticked.
func TestTaskNotice(t *testing.T) {
	withListFile(t, "- Shop\n  - Fix totals\n  - Call the bank\n")
	_, path, s := onNetwork(t)
	s.startLists()
	t.Cleanup(s.lists.close)
	app := newTold(t, path)
	ask(t, app.Client, Call{Do: "notices"})
	l := s.lists.each()[0]
	var id string
	l.ask(func() {
		id = todo.Parse(l.t.Text())[0].Children[1].ID
		if err := l.t.SetEvent(id, time.Now().Add(-time.Minute), "", "", ""); err != nil {
			t.Error(err)
		}
		l.look()
	})
	eventually(t, "it is told", func() bool { return strings.HasPrefix(app.text(), "event: It's time") })
	if n := s.notices.list().All[0]; n.List != l.id || n.Task != id || n.Title != "Call the bank" {
		t.Errorf("%+v", n)
	}
	l.ask(func() {
		if err := l.t.Tick(id, true); err != nil {
			t.Error(err)
		}
	})
	app.says(t, "")
}
