package server

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"claude-terminus/internal/claude"
)

// Runner is a running claude.
type Runner interface {
	claude.Sender
	Stop()
	Wait(time.Duration)
}

// Start starts claude; tests have one of their own.
type Start func(o claude.Options, onMessage func(*claude.Message), onExit func(code int, stderr string)) (Runner, error)

func startClaude(o claude.Options, onMessage func(*claude.Message), onExit func(int, string)) (Runner, error) {
	p, err := claude.Start(o, onMessage, onExit)
	if err != nil {
		return nil, err // not a Runner that holds a nil Process
	}
	return p, nil
}

// Session is a conversation and its claude. mu guards all of it, the claude.Session too, which
// calls back (as its View) while it is held.
type Session struct {
	key     string
	account string
	start   Start

	mu       sync.Mutex
	s        *claude.Session
	run      Runner
	resume   bool
	model    string
	closed   bool
	epoch    int64
	seq      int64
	rows     []*Row
	texts    map[string]*Row // by message
	tools    map[string]*Row // by call
	requests map[string]*Row
	prompts  map[string]bool // the keys of those that came
	stateSeq int64
	pickSeq  int64 // of the choices
	picks    [2]int
	ended    int
	watchers map[chan struct{}]bool
}

func newSession(o Open, start Start) *Session {
	h := &Session{key: o.ID, account: o.Account, start: start, resume: o.Resume, model: o.Model,
		epoch: time.Now().UnixNano(), prompts: map[string]bool{}, watchers: map[chan struct{}]bool{}}
	h.s = claude.NewSession(o.ID, o.Cwd, view{h})
	h.s.Mode = cmp.Or(o.Mode, claude.DefaultMode(o.Cwd))
	h.forget()
	h.Changed()
	return h
}

func (h *Session) forget() {
	h.rows, h.texts, h.tools, h.requests = nil, map[string]*Row{}, map[string]*Row{}, map[string]*Row{}
}

// --- changes ------------------------------------------------------------------------

// touch gives a change its number and tells the watchers, who take it when they can: a slow one
// gets a text that streams in in fewer, bigger steps.
func (h *Session) touch() int64 {
	h.seq++
	for w := range h.watchers {
		select {
		case w <- struct{}{}:
		default: // it has been told, and hasn't looked yet
		}
	}
	return h.seq
}

func (h *Session) add(r *Row) *Row {
	r.N = len(h.rows)
	r.Seq = h.touch()
	h.rows = append(h.rows, r)
	return r
}

// Changed is called by the claude.Session, too.
func (h *Session) Changed() {
	h.stateSeq = h.touch()
	if n := [2]int{len(h.s.Commands), len(h.s.Models)}; n != h.picks {
		h.picks, h.pickSeq = n, h.seq
	}
}

func (h *Session) state() *State {
	s := h.s
	return &State{Key: h.key, ID: s.ID, Cwd: s.Cwd, Account: h.account, Title: s.Title, Color: s.Color,
		State: s.State(), Waiting: s.WaitingText(), Compacting: s.Compacting, Retry: s.Retry, Error: s.Error,
		Mode: s.Mode, Model: s.Model, NoThinking: s.NoThinking, Context: s.ContextUsed, ContextSize: s.ContextWindow(),
		Tokens: s.Tokens(), Waits: s.Waits(), Background: s.Background, Agents: s.Agents, Todos: s.Todos[""], Ended: h.ended}
}

// since is what changed after a number, as JSON: made while mu is held, as rows change. nil if
// nothing did.
func (h *Session) since(epoch, seq int64) (data json.RawMessage, newEpoch, newSeq int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if epoch != h.epoch || seq > h.seq { // another conversation, or another run of the server
		seq = 0
	}
	if seq == h.seq {
		return nil, h.epoch, h.seq
	}
	u := Update{Key: h.key, Epoch: h.epoch, Seq: h.seq}
	for _, r := range h.rows {
		if r.Seq > seq {
			u.Rows = append(u.Rows, r)
		}
	}
	if h.stateSeq > seq {
		u.State = h.state()
	}
	if h.pickSeq > seq {
		u.Choices = &Choices{h.s.Commands, h.s.Models}
	}
	data, err := json.Marshal(u)
	if err != nil { // all of it is ours or was JSON before
		panic(err)
	}
	return data, h.epoch, h.seq
}

// Watch calls f with each update after the given number, until done is closed or f fails.
func (h *Session) Watch(epoch, seq int64, done <-chan struct{}, f func(json.RawMessage) error) {
	news := make(chan struct{}, 1)
	h.mu.Lock()
	h.watchers[news] = true
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.watchers, news)
		h.mu.Unlock()
	}()
	for {
		var data json.RawMessage
		if data, epoch, seq = h.since(epoch, seq); data != nil && f(data) != nil {
			return
		}
		select {
		case <-news:
		case <-done:
			return
		}
	}
}

// --- what claude says ---------------------------------------------------------------

// view is the Session as the claude.View of its claude.Session.
type view struct{ *Session }

func (v view) AssistantText(id, text string, whole bool) {
	if r := v.texts[id]; r != nil {
		if r.Text.Text != text || r.Text.Whole != whole {
			r.Text.Text, r.Text.Whole = text, whole
			r.Seq = v.touch()
		}
		return
	}
	if strings.TrimSpace(text) != "" {
		v.texts[id] = v.add(&Row{Text: &Text{Text: text, Time: time.Now().Format("15:04"), Whole: whole}})
	}
}

func (v view) ToolCall(a *claude.Activity) { v.tools[a.ID] = v.add(&Row{Tool: a}) }

func (v view) ToolDone(a *claude.Activity) {
	if r := v.tools[a.ID]; r != nil {
		r.Seq = v.touch()
	}
}

func (v view) Ask(p *claude.Permission) {
	v.requests[p.ID] = v.add(&Row{Request: &Request{ID: p.ID, Tool: p.Req.ToolName, Name: p.Name(),
		About: p.Req.Description, Input: p.Req.Input, Always: len(p.Req.Suggestions) > 0, Open: true}})
}

func (v view) Settled(p *claude.Permission) {
	if r := v.requests[p.ID]; r != nil {
		r.Request.Open, r.Request.Verdict = false, p.Verdict
		r.Seq = v.touch()
	}
}

func (v view) Note(text string, isError bool) { v.add(&Row{Note: &Note{text, isError}}) }

func (v view) Reset() {
	v.epoch++
	v.forget()
}

func (v view) Finished() { v.end() }
func (v view) Failed()   { v.end() }

func (h *Session) end() {
	h.ended++
	h.Changed()
}

// --- its claude ---------------------------------------------------------------------

// load shows the conversation so far. mu is held.
func (h *Session) load(hist *claude.History) {
	h.s.Resume(hist)
	if hist.Cut {
		h.add(&Row{Note: &Note{Text: "Earlier messages are not shown"}})
	}
	for _, it := range hist.Items {
		switch {
		case it.User != nil:
			h.add(&Row{Prompt: &Prompt{Text: it.User.Text, Images: it.User.Images}})
		case it.Tool != nil:
			h.tools[it.Tool.ID] = h.add(&Row{Tool: it.Tool})
		case it.Shell != nil:
			h.add(&Row{Shell: it.Shell})
		default:
			h.add(&Row{Text: &Text{Text: it.Text, Time: it.Time, Whole: true}})
		}
	}
	h.Changed()
}

// launch starts claude if it doesn't run. mu is held, so that its first message waits for run.
func (h *Session) launch() error {
	if h.closed {
		return errors.New("The session is closed")
	}
	if h.run != nil {
		return nil
	}
	if h.resume {
		if other := claude.HeldBy(h.s.ID, h.account); other != nil {
			return fmt.Errorf("Another Claude has this session open (process %d)", other.Pid)
		}
	}
	if h.account != "" && !claude.LoggedIn(h.account) {
		return errors.New("Not logged in to Claude")
	}
	claude.PrepareAccount(h.account)
	var run Runner
	run, err := h.start(claude.Options{SessionID: h.s.ID, Resume: h.resume, Cwd: h.s.Cwd, Model: h.model, Mode: h.s.Mode,
		Env: claude.AccountEnv(h.account)},
		func(m *claude.Message) {
			h.mu.Lock()
			defer h.mu.Unlock()
			if h.run == run {
				h.s.Handle(m)
			}
		},
		func(code int, stderr string) {
			h.mu.Lock()
			defer h.mu.Unlock()
			if h.run == run {
				h.exited(code, stderr)
			}
		})
	if err != nil {
		return err
	}
	h.run = run
	h.s.Started(run)
	if h.s.NoThinking {
		h.s.SetThinking(false)
	}
	h.Changed()
	return nil
}

func (h *Session) exited(code int, stderr string) {
	h.run = nil
	h.s.Stopped()
	h.resume = claude.FindTranscript(h.s.ID) != ""
	text := "Claude stopped"
	if code != 0 {
		text = fmt.Sprintf("Claude stopped (exit code %d)", code)
	}
	if s := strings.TrimSpace(stderr); s != "" {
		text += ": " + s
	}
	view{h}.Note(text, code != 0)
	h.end()
}

// close stops claude. The returned function waits for its end.
func (h *Session) close() (wait func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	run := h.run
	h.run = nil
	if run == nil {
		return func() {}
	}
	h.s.Stopped()
	h.Changed()
	run.Stop()
	return func() { run.Wait(6 * time.Second) }
}

// --- what the clients do ------------------------------------------------------------

var errAnswered = errors.New("It was answered already")

// do runs a client's call on the session.
func (h *Session) do(c *Call) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	switch c.Do {
	case "prompt":
		return h.prompt(c)
	case "allow", "deny", "answer":
		for _, p := range h.s.Pending {
			if p.ID != c.Request {
				continue
			}
			switch {
			case c.Do == "deny":
				h.s.Deny(p, c.Text)
			case p.IsQuestion() != (c.Do == "answer"):
				return errors.New("A question needs an answer, and a permission a yes or no")
			case c.Do == "answer":
				h.s.Answer(p, c.Answers)
			default:
				h.s.Allow(p, c.Always)
			}
			return nil
		}
		return errAnswered // on another device, or Claude no longer needs it
	}
	if h.run == nil {
		return errors.New("Claude is not running")
	}
	switch c.Do {
	case "interrupt":
		h.s.Interrupt()
	case "background":
		h.s.ToBackground()
	case "stop-task":
		h.s.StopTask(c.Text)
	case "mode":
		h.s.SetMode(c.Text)
	case "rename":
		h.s.Rename(c.Text)
	case "model":
		for _, m := range h.s.Models {
			if m.Value == c.Text {
				h.model = m.Value
				h.s.SetModel(m)
				return nil
			}
		}
		return fmt.Errorf("There is no model %q", c.Text)
	default:
		return fmt.Errorf("Unknown call %q", c.Do)
	}
	return nil
}

func (h *Session) prompt(c *Call) error {
	p := c.Prompt
	if p == nil || strings.TrimSpace(p.Text) == "" && len(p.Images) == 0 {
		return errors.New("The prompt is empty")
	}
	if len(c.Media) != len(p.Images) {
		return errors.New("Each image needs its type")
	}
	if p.Key != "" && h.prompts[p.Key] {
		return nil // it came before the connection was lost
	}
	if err := h.launch(); err != nil {
		return err
	}
	if p.Key != "" {
		h.prompts[p.Key] = true
	}
	var images []claude.Image
	for i, data := range p.Images {
		images = append(images, claude.Image{MediaType: c.Media[i], Data: data})
	}
	h.add(&Row{Prompt: p})
	h.s.Prompt(p.Text, images)
	return nil
}
