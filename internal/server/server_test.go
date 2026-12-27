package server

import (
	"encoding/json"
	"fmt"
	"net"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"claude-terminus/internal/claude"
)

const id = "11111111-2222-3333-4444-555555555555"

// fake stands in for claude: it keeps what it is sent, and says what a test has it say.
type fake struct {
	mu   sync.Mutex
	sent []string
	say  func(*claude.Message)
	exit func(int, string)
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
	f.say(&m)
}

// device is a client that keeps its copy of the session, as an app does.
type device struct {
	*Client
	mu   sync.Mutex
	copy Copy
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
	d.Client, err = Connect(c, func(u *Update) {
		d.mu.Lock()
		defer d.mu.Unlock()
		d.copy.Apply(u)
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
	for range 400 {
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
		eventually(t, fmt.Sprintf("device %d shows\n%s\nbut\n%s", i, want, d.text()), func() bool { return d.text() == want })
	}
}

// setUp gives a server with one new session, its claude (once started) and where to connect.
func setUp(t *testing.T) (f *fake, path string) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	f = &fake{}
	s := New()
	s.start = func(o claude.Options, say func(*claude.Message), exit func(int, string)) (Runner, error) {
		f.say, f.exit = say, exit
		return f, nil
	}
	path = filepath.Join(t.TempDir(), "s.sock")
	l, err := ListenLocal(path)
	if err != nil {
		t.Fatal(err)
	}
	go s.Serve(l)
	t.Cleanup(func() { l.Close(); s.Close() })
	if err := s.open(&Open{ID: id, Cwd: t.TempDir()}); err != nil {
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
	shows(t, "> Hi\n? Bash Not answered\n- Claude stopped (exit code 1): it broke", d)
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
	for _, o := range []*Open{nil, {ID: "../../etc/passwd", Cwd: "/"}, {ID: id, Cwd: "relative"}, {ID: id, Cwd: "/no/such/folder"}, {ID: id, Cwd: "/", Account: "nobody-has-this"}} {
		if s.open(o) == nil {
			t.Errorf("opened %+v", o)
		}
	}
}
