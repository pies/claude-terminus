package server

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"terminus/internal/claude"
)

const id = "11111111-2222-3333-4444-555555555555"

// fake stands in for claude: it keeps what it is sent, and says what a test has it say.
type fake struct {
	mu   sync.Mutex
	sent []string
	say  func(*claude.Message)
	exit func(int, string)
	runs []claude.Options // it was started with
}

func (f *fake) Send(v any) {
	data, _ := json.Marshal(v)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, string(data))
}
func (f *fake) Stop()              {}
func (f *fake) Wait(time.Duration) {}

// got counts the messages with all of these in them.
func (f *fake) got(parts ...string) (n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
next:
	for _, s := range f.sent {
		for _, p := range parts {
			if !strings.Contains(s, p) {
				continue next
			}
		}
		n++
	}
	return n
}

func (f *fake) says(t *testing.T, line string) {
	t.Helper()
	var m claude.Message
	if err := json.Unmarshal([]byte(line), &m); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	say := f.say
	f.mu.Unlock()
	say(&m)
}

func (f *fake) starts() []claude.Options {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.runs)
}

// device is a client that keeps its copy of the session, as an app does.
type device struct {
	*Client
	mu   sync.Mutex
	copy Copy
	over *Overview
	lost chan struct{}
}

func (d *device) connect(t *testing.T, path string) {
	t.Helper()
	c, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	lost := make(chan struct{})
	d.lost = lost
	d.Client, err = Connect(c, func(u *Update, o *Overview) {
		d.mu.Lock()
		defer d.mu.Unlock()
		if o != nil {
			d.over = o
		} else {
			d.copy.Apply(u)
		}
	}, func() { close(lost) })
	if err != nil {
		t.Fatal(err)
	}
	d.mu.Lock()
	epoch, seq := d.copy.Epoch, d.copy.Seq
	d.mu.Unlock()
	d.must(t, Call{Do: "watch", Key: id, Epoch: epoch, Seq: seq})
}

func (d *device) must(t *testing.T, c Call) {
	t.Helper()
	c.Key = id
	if _, err := d.Call(c); err != nil {
		t.Fatalf("%s: %v", c.Do, err)
	}
}

// text is the conversation, a line for each row.
func (d *device) text() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []string
	for i, r := range d.copy.Rows {
		if r.N != i {
			return fmt.Sprintf("row %d is at %d", r.N, i)
		}
		switch {
		case r.Prompt != nil:
			out = append(out, "> "+r.Prompt.Text)
		case r.Text != nil:
			out = append(out, r.Text.Text)
		case r.Tool != nil:
			out = append(out, fmt.Sprintf("%s %v %s", r.Tool.Name, r.Tool.Done, r.Tool.Text))
		case r.Request != nil:
			out = append(out, "? "+r.Request.Name+" "+r.Request.Verdict)
		case r.Shell != nil:
			out = append(out, fmt.Sprintf("! %s: %s%s", r.Shell.Command, r.Shell.Out, r.Shell.Err))
		case r.Note != nil:
			out = append(out, "- "+r.Note.Text)
		}
	}
	return strings.Join(out, "\n")
}

func (d *device) state() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.copy.State == nil {
		return "none"
	}
	return d.copy.State.State
}

func eventually(t *testing.T, what string, f func() bool) {
	t.Helper()
	for range 2000 {
		if f() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("never: " + what)
}

func shows(t *testing.T, want string, all ...*device) {
	t.Helper()
	for i, d := range all {
		for n := 0; d.text() != want; n++ {
			if n == 2000 {
				t.Fatalf("device %d never shows\n%s\nbut\n%s", i, want, d.text())
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
}

var lastServer *Server // of setUp

// setUp gives a server with one new session, its claude (once started) and where to connect.
func setUp(t *testing.T) (f *fake, path string) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	f = &fake{}
	s := New()
	lastServer = s
	s.start = func(o claude.Options, say func(*claude.Message), exit func(int, string)) (Runner, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.say, f.exit, f.runs = say, exit, append(f.runs, o)
		return f, nil
	}
	path = filepath.Join(t.TempDir(), "s.sock")
	l, err := ListenLocal(path)
	if err != nil {
		t.Fatal(err)
	}
	go s.Serve(l)
	t.Cleanup(func() { l.Close(); s.Close() })
	if _, err := s.open(&Open{ID: id, Setup: Setup{Cwd: t.TempDir()}}); err != nil {
		t.Fatal(err)
	}
	return f, path
}

func delta(text string) string {
	return `{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"` + text + `"}}}`
}

const messageStart = `{"type":"stream_event","event":{"type":"message_start","message":{"id":"m1"}}}`
const askBash = `{"type":"control_request","request_id":"p1","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"ls"}}}`

func TestTwoDevices(t *testing.T) {
	f, path := setUp(t)
	desk, phone := &device{}, &device{}
	desk.connect(t, path)
	phone.connect(t, path)

	desk.must(t, Call{Do: "prompt", Prompt: &Prompt{Key: "a", Text: "Hi"}})
	shows(t, "> Hi", desk, phone)
	eventually(t, "the phone sees it work", func() bool { return phone.state() == "working" })
	f.says(t, messageStart)
	f.says(t, delta("Hel"))
	shows(t, "> Hi\nHel", desk, phone)
	f.says(t, delta("lo"))
	shows(t, "> Hi\nHello", desk, phone)

	f.says(t, askBash)
	shows(t, "> Hi\nHello\n? Bash ", desk, phone)
	phone.must(t, Call{Do: "allow", Request: "p1"})
	shows(t, "> Hi\nHello\n? Bash Allowed", desk, phone)
	if _, err := desk.Call(Call{Do: "deny", Key: id, Request: "p1"}); err == nil || err.Error() != errAnswered.Error() {
		t.Errorf("the second answer: %v", err)
	}
	if n := f.got("control_response", "p1"); n != 1 {
		t.Errorf("claude got %d answers", n)
	}

	f.says(t, `{"type":"assistant","message":{"id":"m1","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"ls"}}]}}`)
	f.says(t, `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"files"}]}}`)
	shows(t, "> Hi\nHello\n? Bash Allowed\nBash true files", desk, phone)
	f.says(t, `{"type":"result","subtype":"success"}`)
	eventually(t, "both see it is idle", func() bool { return desk.state() == "idle" && phone.state() == "idle" })
	if !reflect.DeepEqual(desk.copy, phone.copy) {
		t.Error("the devices differ")
	}
}

// A phone that was away gets what it missed, and only that; a prompt sent again is still one.
func TestLostConnection(t *testing.T) {
	f, path := setUp(t)
	desk, phone := &device{}, &device{}
	desk.connect(t, path)
	phone.connect(t, path)
	phone.must(t, Call{Do: "prompt", Prompt: &Prompt{Key: "a", Text: "Hi"}})
	f.says(t, messageStart)
	f.says(t, delta("One"))
	shows(t, "> Hi\nOne", desk, phone)
	phone.Close()
	<-phone.lost
	first := phone.copy.Rows[0]
	f.says(t, delta(" two"))
	desk.must(t, Call{Do: "prompt", Prompt: &Prompt{Key: "b", Text: "More"}})
	shows(t, "> Hi\nOne two\n> More", desk)
	phone.connect(t, path)
	shows(t, "> Hi\nOne two\n> More", phone)
	if phone.copy.Rows[0] != first {
		t.Error("the first row came again")
	}
	phone.must(t, Call{Do: "prompt", Prompt: &Prompt{Key: "a", Text: "Hi"}})
	if n := f.got(`"type":"user"`, "Hi"); n != 1 {
		t.Errorf("claude got the prompt %d times", n)
	}
}

func TestClear(t *testing.T) {
	f, path := setUp(t)
	desk, phone := &device{}, &device{}
	desk.connect(t, path)
	phone.connect(t, path)
	desk.must(t, Call{Do: "prompt", Prompt: &Prompt{Text: "Hi"}})
	shows(t, "> Hi", desk, phone)
	phone.Close()
	<-phone.lost
	f.says(t, `{"type":"conversation_reset"}`)
	shows(t, "", desk)
	desk.must(t, Call{Do: "prompt", Prompt: &Prompt{Text: "New"}})
	phone.connect(t, path) // it has more rows of the old one than there are now
	shows(t, "> New", desk, phone)
}

func TestClaudeStops(t *testing.T) {
	f, path := setUp(t)
	d := &device{}
	d.connect(t, path)
	d.must(t, Call{Do: "prompt", Prompt: &Prompt{Text: "Hi"}})
	f.says(t, askBash)
	f.exit(1, "it broke")
	shows(t, "> Hi\n? Bash Not answered\n- The session stopped (exit code 1): it broke", d)
	if _, err := d.Call(Call{Do: "interrupt", Key: id}); err == nil {
		t.Error("interrupted a claude that does not run")
	}
	d.must(t, Call{Do: "prompt", Prompt: &Prompt{Text: "Again"}}) // starts it again
	eventually(t, "it works again", func() bool { return d.state() == "working" })
}

func TestRefused(t *testing.T) {
	_, path := setUp(t)
	c, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	k := &Client{c: c}
	k.c.Write([]byte(`{"id":1,"do":"sessions"}` + "\n")) // without a hello
	buf := make([]byte, 1000)
	n, _ := c.Read(buf)
	if s := string(buf[:n]); strings.Contains(s, `"sessions"`) || !strings.Contains(s, "different versions") {
		t.Errorf("got %s", s)
	}
	if _, err := ListenLocal(path); err == nil {
		t.Error("a second server took the socket")
	}
	s := New()
	for _, o := range []*Open{nil, {ID: "../../etc/passwd", Setup: Setup{Cwd: "/"}}, {ID: id, Setup: Setup{Cwd: "relative"}},
		{ID: id, Setup: Setup{Cwd: "/no/such/folder"}}, {ID: id, Setup: Setup{Cwd: "/", Account: "nobody-has-this"}}, {ID: id, Fork: "../x", Setup: Setup{Cwd: "/"}}} {
		if _, err := s.open(o); err == nil {
			t.Errorf("opened %+v", o)
		}
	}
}

// A ! command shows on both devices while it runs, either can type to it, and Claude gets the end.
func TestShell(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	f, path := setUp(t)
	desk, phone := &device{}, &device{}
	desk.connect(t, path)
	phone.connect(t, path)
	desk.must(t, Call{Do: "shell", Text: "echo Name?; read x; echo Hi $x; exit 3"})
	shows(t, "! echo Name?; read x; echo Hi $x; exit 3: Name?", desk, phone)
	if _, err := phone.Call(Call{Do: "shell", Key: id, Text: "ls"}); err == nil {
		t.Error("two commands at once")
	}
	phone.must(t, Call{Do: "type", Text: "Ann\r"})
	want := "! echo Name?; read x; echo Hi $x; exit 3: Name?\nAnn\nHi AnnExit code 3"
	shows(t, want, desk, phone)
	eventually(t, "claude gets it", func() bool { return f.got("bash-stdout", "Hi Ann", "Exit code 3") == 1 })
	phone.must(t, Call{Do: "shell", Text: "sleep 60"})
	desk.must(t, Call{Do: "stop-shell"})
	shows(t, want+"\n! sleep 60: ^CStopped", desk, phone)
}

func TestQuery(t *testing.T) {
	f, path := setUp(t)
	d := &device{}
	d.connect(t, path)
	if _, err := d.Call(Call{Do: "query", Key: id, Text: "get_status"}); err == nil {
		t.Error("an answer without claude")
	}
	d.must(t, Call{Do: "prompt", Prompt: &Prompt{Text: "Hi"}})
	got := make(chan string)
	go func() {
		r, err := d.Call(Call{Do: "query", Key: id, Text: "get_status", Fields: map[string]any{"all": true}})
		if err != nil {
			got <- err.Error()
			return
		}
		got <- string(r.Result)
	}()
	eventually(t, "claude is asked", func() bool { return f.got("get_status", `"all":true`) == 1 })
	d.must(t, Call{Do: "mode", Text: "plan"}) // the others don't wait for it
	var ask struct {
		ID string `json:"request_id"`
	}
	for _, s := range f.sent {
		if strings.Contains(s, "get_status") {
			json.Unmarshal([]byte(s), &ask)
		}
	}
	f.says(t, `{"type":"control_response","response":{"subtype":"success","request_id":"`+ask.ID+`","response":{"ok":1}}}`)
	if s := <-got; s != `{"ok":1}` {
		t.Errorf("got %s", s)
	}
}

// Another setup waits for Claude to be done; a prompt sent while it starts again is not lost.
func TestReload(t *testing.T) {
	f, path := setUp(t)
	d := &device{}
	d.connect(t, path)
	d.must(t, Call{Do: "prompt", Prompt: &Prompt{Text: "Hi"}})
	d.must(t, Call{Do: "reload", Setup: &Setup{Cwd: "/", Effort: "low", Env: []string{"A=1"}}})
	eventually(t, "it waits", func() bool { d.mu.Lock(); defer d.mu.Unlock(); return d.copy.State != nil && d.copy.State.Stale })
	if n := len(f.starts()); n != 1 {
		t.Fatalf("started %d times", n)
	}
	f.says(t, `{"type":"result","subtype":"success"}`)
	eventually(t, "it starts again", func() bool { return len(f.starts()) == 2 })
	if o := f.starts()[1]; o.Cwd != "/" || o.Effort != "low" || !slices.Contains(o.Env, "A=1") {
		t.Errorf("started with %+v", o)
	}
	d.must(t, Call{Do: "reload", Now: true})
	d.must(t, Call{Do: "prompt", Prompt: &Prompt{Key: "b", Text: "More"}})
	shows(t, "> Hi\n> More", d)
	eventually(t, "claude gets it once", func() bool { return f.got(`"type":"user"`, "More") == 1 })
	if n := len(f.starts()); n != 3 {
		t.Errorf("started %d times", n)
	}
	if _, err := d.Call(Call{Do: "reload", Key: id, Setup: &Setup{Cwd: "/no/such/folder"}}); err == nil {
		t.Error("moved to a folder that isn't there")
	}
}

// Who follows the overview hears of sessions that open, work and close, and of the limits.
func TestOverview(t *testing.T) {
	f, path := setUp(t)
	desk, phone := &device{}, &device{}
	desk.connect(t, path)
	phone.connect(t, path)
	phone.must(t, Call{Do: "follow"})
	is := func(what string, want ...string) {
		t.Helper()
		eventually(t, what, func() bool {
			phone.mu.Lock()
			defer phone.mu.Unlock()
			var got []string
			if phone.over != nil {
				for _, s := range phone.over.Sessions {
					got = append(got, s.Key[:1]+s.State)
				}
			}
			return slices.Equal(got, want)
		})
	}
	is("one is open", "1")
	const other = "22222222-2222-3333-4444-555555555555"
	if _, err := desk.Call(Call{Do: "open", Open: &Open{ID: other, Setup: Setup{Cwd: "/"}}}); err != nil {
		t.Fatal(err)
	}
	is("another opened", "1", "2")
	kept := make(chan []claude.Limit, 1)
	lastServer.keepLimits = func(_ string, l []claude.Limit) { kept <- l }
	desk.must(t, Call{Do: "prompt", Prompt: &Prompt{Text: "Hi"}})
	is("one works", "1working", "2")
	f.says(t, `{"type":"rate_limit_event","rate_limit_info":{"unifiedWindows":{"five_hour":{"utilization":0.5}}}}`)
	eventually(t, "the limits come", func() bool {
		phone.mu.Lock()
		defer phone.mu.Unlock()
		l := phone.over.Limits[""]
		return len(l) == 1 && l[0].Key == "session" && l[0].Percent == 50
	})
	if l := <-kept; len(l) != 1 || l[0].Percent != 50 {
		t.Errorf("kept %v", l)
	}
	if _, err := desk.Call(Call{Do: "close", Key: other}); err != nil {
		t.Fatal(err)
	}
	is("one closed", "1working")
}

// Copy is what a client has of a session.
type Copy struct {
	Epoch, Seq int64
	Rows       []*Row
	State      *State
	Choices    *Choices
}

// Apply takes an update in. reset says that it is a new conversation: all rows are new.
func (c *Copy) Apply(u *Update) (reset bool) {
	if u.Epoch != c.Epoch {
		reset = c.Epoch != 0
		c.Epoch, c.Rows = u.Epoch, nil
	}
	c.Seq = u.Seq
	for _, r := range u.Rows { // in their order, so a new one is the next
		if r.N < len(c.Rows) {
			c.Rows[r.N] = r
		} else {
			c.Rows = append(c.Rows, r)
		}
	}
	if u.State != nil {
		c.State = u.State
	}
	if u.Choices != nil {
		c.Choices = u.Choices
	}
	return reset
}

// A device that comes to a long session is told that there is more, and gets it when it asks.
func TestHistory(t *testing.T) {
	claude.ProjectsDir = t.TempDir()
	_, path := setUp(t)
	var b strings.Builder
	const n, long = 500, "0d3c1c52-3a4e-4f7a-9c55-0123456789ab"
	for i := range n {
		fmt.Fprintf(&b, `{"type":"user","cwd":"/tmp","message":{"role":"user","content":"p%d"}}`+"\n", i)
	}
	dir := filepath.Join(claude.ProjectsDir, "-tmp")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, long+".jsonl"), []byte(b.String()), 0o600)
	k := &device{}
	k.connect(t, path)
	defer k.Close()
	r, err := k.Call(Call{Do: "open", Open: &Open{ID: long, Resume: true, Setup: Setup{Cwd: "/tmp"}}})
	if err != nil {
		t.Fatal(err)
	}
	h := lastServer.find(r.Key)
	h.mu.Lock()
	rows := slices.Clone(h.rows)
	h.mu.Unlock()
	if rows[0].Note == nil || rows[0].Note.Past == 0 {
		t.Fatalf("starts with %+v", rows[0])
	}
	past, rows := rows[0].Note.Past, rows[1:]
	for past > 0 {
		p, err := k.Call(Call{Do: "history", Key: r.Key, Past: past})
		if err != nil || p.Past == nil || p.Past.Past >= past {
			t.Fatal(p, err)
		}
		rows, past = append(p.Past.Rows, rows...), p.Past.Past
	}
	for i, r := range rows {
		if len(rows) != n || r.Prompt == nil || r.Prompt.Text != fmt.Sprintf("p%d", i) {
			t.Fatalf("%d rows; %d is %+v", len(rows), i, r)
		}
	}
}

func TestLimitsStayOverARestart(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	claude.SaveUsage("", []claude.Limit{{Key: "weekly_all", Percent: 40}})
	s := New()
	s.readLimits()
	if l := s.Overview().Limits[""]; len(l) != 1 || l[0].Percent != 40 {
		t.Errorf("limits %v", l)
	}
}
