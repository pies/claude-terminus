package server

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"terminus/internal/claude"
	"terminus/internal/service"
	"terminus/internal/shell"
	"terminus/internal/vault"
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
	key      string
	start    Start
	onChange func() // its State changed; nothing is held back by it
	onLimits func(account string, limits []claude.Limit)

	now atomic.Value // the ID it has now: /clear changes it

	mu         sync.Mutex
	s          *claude.Session
	run        Runner
	resume     bool
	fork, at   string
	setup      Setup
	check      bool // see State.Check
	vaults     *vault.Server
	main       *mainServer
	login      string // when claude started: what the main server lent
	usesVault  string // when claude started: its ID
	lent       bool   // it is the main server's
	stale      bool   // claude starts again once it is idle
	closed     bool
	shell      *shell.Command // the ! command that runs
	shellRow   *Row
	program    string  // which Claude Code runs (claude.ProgramNow)
	idle       int     // how often in a row the server found it idle, with nobody there
	starting   bool    // the claude before is still ending
	held       []*Call // prompts that came meanwhile
	epoch      int64
	seq        int64
	rows       []*Row
	from       string          // the session whose conversation was loaded: this one, or the one it goes on from
	texts      map[string]*Row // by message
	tools      map[string]*Row // by call
	requests   map[string]*Row
	prompts    map[string]bool // the keys of those that came
	stateSeq   int64
	pickSeq    int64 // of the choices
	picks      [2]int
	ended      int
	icon       *Icon
	mcp        func(session string) string // its --mcp-config, if the to-do list is elsewhere
	onTurn     func(session string)        // one ended
	renamed    func(old, id string)        // it goes on with another ID
	notices    *notices
	programNow func() string // which Claude Code is installed
	last       *Notice       // how its last turn ended, if the user should know
	noticed    bool          // the notices have one of it
	focus      string        // the device (Call.From) where the user last did something in it: it shows the notices
	watchers   map[chan struct{}]bool

	mates     *mates // nil: none (mates.go)
	kin       kin
	mate      mate   // what the others know of it
	mateCwd   string // that its root is for
	matesTold string // what it knows of them
	treeTold  bool   // it knows that it is a child with its own worktree (worktree.go)
	paused    bool   // the user stopped it, and said nothing since
}

func newSession(o Open, start Start, onChange func(), onLimits func(string, []claude.Limit)) *Session {
	h := &Session{key: o.ID, start: start, onChange: onChange, onLimits: onLimits, resume: o.Resume, fork: o.Fork, at: o.At,
		setup: o.Setup, check: o.forTask, epoch: time.Now().UnixNano(), prompts: map[string]bool{}, watchers: map[chan struct{}]bool{}}
	h.s = claude.NewSession(o.ID, o.Cwd, view{h})
	h.s.Mode = cmp.Or(o.Mode, claude.DefaultMode(o.Cwd))
	h.s.Title, h.s.Color, h.s.NoThinking = o.Title, o.Color, o.NoThinking
	h.s.OnLimits = func(l []claude.Limit) { h.onLimits(h.setup.Account, l) }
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
	if was, _ := h.now.Swap(h.s.ID).(string); was != "" && was != h.s.ID && h.renamed != nil {
		go h.renamed(was, h.s.ID)
	}
	if n := [2]int{len(h.s.Commands), len(h.s.Models)}; n != h.picks {
		h.picks, h.pickSeq = n, h.seq
	}
	h.share()
	h.tell()
	h.onChange()
	if h.stale && h.run != nil && !h.inUse() {
		go h.renew() // not now: the claude.Session is in the middle of something
	}
}

func (h *Session) state() *State {
	s := h.s
	return &State{Key: h.key, ID: s.ID, Cwd: s.Cwd, Account: h.setup.Account, Title: s.Title, Color: s.Color,
		State: s.State(), Waiting: s.WaitingText(), Busy: s.Busy, Interrupted: s.Interrupted, Starting: h.starting, Compacting: s.Compacting, Retry: s.Retry, Error: s.Error,
		Mode: s.Mode, Model: s.Model, NoThinking: s.NoThinking, Context: s.ContextUsed, ContextSize: s.ContextWindow(),
		Tokens: s.Tokens(), Waits: s.Waits(), Background: s.Background, Agents: s.Agents, Todos: s.Todos, Shell: h.shell != nil, Stale: h.stale, Ended: h.ended, Vault: h.vaultID(), Icon: h.icon, Check: h.check, Focus: h.focus}
}

// since is what changed after a number, as JSON: made while mu is held, as rows change. nil if
// nothing did.
func (h *Session) since(epoch, seq int64, light bool) (data json.RawMessage, newEpoch, newSeq int64) {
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
			if light {
				r = lite(r)
			}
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
func (h *Session) Watch(epoch, seq int64, light bool, done <-chan struct{}, f func(json.RawMessage) error) {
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
		if data, epoch, seq = h.since(epoch, seq, light); data != nil && f(data) != nil {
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

func (v view) ToolCall(a *claude.Activity) {
	v.tools[a.ID] = v.add(&Row{Tool: a})
	if v.mates != nil {
		if note := v.mates.clashNote(v.Session); note != "" {
			v.s.Tell(note)
		}
	}
}

func (v view) ToolDone(a *claude.Activity) {
	if r := v.tools[a.ID]; r != nil {
		r.Seq = v.touch()
	}
	v.changedFiles(a.Changes)
}

func (v view) Ask(p *claude.Permission) {
	v.requests[p.ID] = v.add(&Row{Request: &Request{ID: p.ID, Tool: p.Req.ToolName, Name: p.Name(),
		About: p.Req.Description, Input: p.Req.Input, Suggestions: p.Req.Suggestions, Open: true}})
}

func (v view) Settled(p *claude.Permission) {
	if r := v.requests[p.ID]; r != nil {
		r.Request.Open, r.Request.Verdict = false, p.Verdict
		r.Seq = v.touch()
	}
}

func (v view) Note(text string, isError bool) { v.add(&Row{Note: &Note{Text: text, Error: isError}}) }

func (v view) Reset() {
	v.epoch++
	v.treeTold = false
	v.mate.about, v.matesTold = "", "" // the new conversation is about nothing yet, and knows of nobody
	v.forget()
}

func (v view) Finished() { v.end(v.endNotice(false)) }
func (v view) Failed()   { v.end(v.endNotice(true)) }

func (h *Session) end(news *Notice) {
	h.ended++
	h.last = news
	if h.onTurn != nil {
		go h.onTurn(h.s.ID)
	}
	h.Changed()
}

// --- its claude ---------------------------------------------------------------------

// load shows the conversation so far, which is that of the session from. mu is held.
func (h *Session) load(from string, hist *claude.History) {
	h.s.Resume(hist)
	if h.from = from; hist.Cut {
		h.add(&Row{Note: &Note{Text: "Earlier messages are not shown", Past: hist.Past}})
	}
	for _, r := range historyRows(hist) {
		if h.add(r); r.Tool != nil {
			h.tools[r.Tool.ID] = r
		}
		if r.Prompt != nil {
			h.asked(r.Prompt.Text)
		}
	}
	h.Changed()
}

func historyRows(hist *claude.History) (out []*Row) {
	for _, it := range hist.Items {
		r := &Row{}
		switch {
		case it.User != nil:
			r.Prompt = &Prompt{Text: it.User.Text, Images: it.User.Images, Side: it.User.Side}
		case it.Tool != nil:
			r.Tool = it.Tool
		case it.Shell != nil:
			r.Shell = &Shell{Command: it.Shell.Command, Out: it.Shell.Out, Err: it.Shell.Err}
		default:
			r.Text = &Text{Text: it.Text, Time: it.Time, Whole: true}
		}
		out = append(out, r)
	}
	return out
}

// launch starts claude if it doesn't run. mu is held, so that its first message waits for run.
func (h *Session) launch() error {
	if h.closed {
		return errors.New("The session is closed")
	}
	if h.run != nil {
		return nil
	}
	if h.starting {
		return errors.New("The session is starting again: try once more in a moment")
	}
	if h.resume {
		if other := claude.HeldBy(h.s.ID, h.setup.Account); other != nil {
			return fmt.Errorf("Another program has this session open (process %d)", other.Pid)
		}
	}
	o := h.setup
	if o.Account != "" && !claude.LoggedIn(o.Account) {
		return errors.New("Not logged in to Claude")
	}
	if h.mcp != nil {
		o.MCP = cmp.Or(h.mcp(h.s.ID), o.MCP)
	}
	claude.PrepareAccount(o.Account)
	program := ""
	if h.programNow != nil {
		program = h.programNow()
	}
	var run Runner
	run, err := h.start(claude.Options{SessionID: h.s.ID, Resume: h.resume, Cwd: o.Cwd, Model: o.Model, Mode: h.s.Mode,
		Env: h.env(), Effort: o.Effort, Dirs: o.Dirs, Fork: h.fork, At: h.at, MCP: o.MCP, Allow: o.Allow},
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
	h.run, h.stale, h.program = run, false, program
	h.usesVault, h.login = h.vaultID(), h.lentLogin()
	_, h.lent = h.lentVault()
	h.s.Started(run)
	if h.s.NoThinking {
		h.s.SetThinking(false)
	}
	if !h.resume && h.fork != "" && h.s.Title != "" {
		h.s.Rename(h.s.Title) // else it has the other one's name
	}
	h.wantVault()
	h.Changed()
	return nil
}

// env is what its programs get besides the server's own variables.
func (h *Session) env() []string {
	return slices.Concat(service.Environment(), claude.AccountEnv(h.setup.Account), h.setup.Env, h.vaultEnv(), h.loginEnv())
}

// inUse is whether starting claude again would cut something off.
func (h *Session) inUse() bool {
	return h.s.Busy || h.shell != nil || len(h.s.Pending)+len(h.s.Background)+len(h.s.Agents) > 0
}

func (h *Session) renew() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.stale && h.run != nil && !h.inUse() {
		h.restart()
	}
}

// reload has claude start again, with what changed in its setup: now, or once it is idle.
func (h *Session) reload(setup *Setup, now bool) error {
	if setup != nil {
		if err := setup.check(); err != nil {
			return err
		}
		if old := h.setup; setup.part {
			setup.Allow, setup.Env, setup.Vault, setup.MCP, setup.part = old.Allow, old.Env, old.Vault, old.MCP, false
		}
		h.setup = *setup
		h.s.Cwd = setup.Cwd
	}
	switch {
	case h.starting:
		return nil // with the new setup
	case h.run == nil:
		h.resume = claude.FindTranscript(h.s.ID) != ""
		return h.launch()
	case now || !h.inUse():
		h.restart()
	default:
		h.stale = true
		h.Changed()
	}
	return nil
}

// begin starts claude, or takes over the one that runs: that starts again, once it is idle, if it
// has something of the app before that is gone.
func (h *Session) begin(setup *Setup) error {
	if h.starting {
		return nil
	}
	if h.run == nil {
		return h.reload(setup, true)
	}
	if setup == nil || setup.part || setup.Cwd == h.setup.Cwd && setup.Account == h.setup.Account && slices.Equal(setup.Env, h.setup.Env) && setup.Vault == h.setup.Vault {
		return nil
	}
	return h.reload(setup, false)
}

func (h *Session) restart() {
	run := h.run
	h.run, h.stale, h.starting = nil, false, true
	h.s.Stopped()
	h.Changed()
	run.Stop()
	go func() {
		run.Wait(6 * time.Second) // both would write the transcript
		h.mu.Lock()
		defer h.mu.Unlock()
		h.starting = false
		if h.closed {
			return
		}
		h.resume = claude.FindTranscript(h.s.ID) != ""
		if err := h.launch(); err != nil {
			view{h}.Note(err.Error(), true)
		}
		waiting := h.held
		h.held = nil
		for _, c := range waiting {
			if err := h.prompt(c); err != nil {
				view{h}.Note(err.Error(), true)
			}
		}
	}()
}

func (h *Session) exited(code int, stderr string) {
	h.run = nil
	h.s.Stopped()
	h.resume = claude.FindTranscript(h.s.ID) != ""
	text := "The session stopped"
	if code != 0 {
		text = fmt.Sprintf("The session stopped (exit code %d)", code)
	}
	if s := strings.TrimSpace(stderr); s != "" {
		text += ": " + s
	}
	if code == 127 { // the login shell found no claude
		text = "Claude Code isn't installed on this computer, or isn't on the login shell's PATH. Install it from https://claude.com/claude-code, then start again"
	}
	view{h}.Note(text, code != 0)
	var news *Notice
	if code != 0 {
		news = &Notice{Kind: "failed", Urgent: true, Body: text}
	}
	h.end(news)
}

// stop ends claude, and waits for that. The session stays.
func (h *Session) stop() {
	h.mu.Lock()
	run := h.run
	h.run, h.stale = nil, false
	if run != nil {
		h.s.Stopped()
		h.resume = claude.FindTranscript(h.s.ID) != ""
		h.Changed()
		run.Stop()
	}
	h.mu.Unlock()
	if run != nil {
		run.Wait(6 * time.Second)
	}
}

// unused is whether it was idle, with nobody there, each of the last n times it was asked.
func (h *Session) unused(n int) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.watchers) > 0 || h.starting || h.inUse() {
		h.idle = 0
		return false
	}
	h.idle++
	return h.idle >= n
}

// query asks Claude Code for something. f is called without mu held.
func (h *Session) query(c *Call, f func(json.RawMessage, error)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.s.Query(c.Text, c.Fields, func(data json.RawMessage, err error) { go f(data, err) })
}

// close stops claude. The returned function waits for its end.
func (h *Session) close() (wait func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.closeNow()
}

// closeIdle closes it unless that would stop something.
func (h *Session) closeIdle() (wait func(), ok bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.inUse() || h.starting {
		return nil, false
	}
	return h.closeNow(), true
}

func (h *Session) closeNow() (wait func()) {
	h.closed = true
	if h.mates != nil {
		h.mates.drop(h)
	}
	if h.shell != nil {
		h.shell.Hangup()
	}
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
	case "shell":
		return h.runShell(c.Text)
	case "type", "stop-shell":
		if h.shell == nil {
			return errors.New("The command has ended")
		}
		if c.Do == "type" {
			h.shell.Type(c.Text)
		} else {
			h.shell.Interrupt()
		}
		return nil
	case "color":
		h.s.Color = c.Text
		h.Changed()
		return nil
	case "icon":
		return h.setIcon(c.Icon)
	case "start":
		return h.begin(c.Setup)
	case "reload":
		return h.reload(c.Setup, c.Now)
	}
	if h.run == nil {
		return errors.New("The session is not running")
	}
	switch c.Do {
	case "interrupt":
		h.paused = h.s.Busy
		h.s.Interrupt()
	case "background":
		h.s.ToBackground()
	case "stop-task":
		h.s.StopTask(c.Text)
	case "mode":
		h.s.SetMode(c.Text)
	case "thinking":
		h.s.SetThinking(c.Text != "off")
	case "rename":
		h.s.Rename(c.Text)
	case "model":
		for _, m := range h.s.Models {
			if m.Value == c.Text {
				h.setup.Model = m.Value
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
	if h.starting {
		h.held = append(h.held, c)
		return nil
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
	text := p.Text
	if p.Side != nil {
		text = p.Side.Note() + text
	}
	if !strings.HasPrefix(text, "/") { // (a command has to be all of its message)
		h.s.Note = h.treeNote() + h.matesNote()
	}
	h.asked(p.Text)
	h.paused = false
	h.s.Prompt(text, images)
	return nil
}

// --- ! commands ---------------------------------------------------------------------

const shellLines = 20 // shown of a command that runs

// runShell runs a ! command, and gives Claude what it showed.
func (h *Session) runShell(command string) error {
	switch {
	case strings.TrimSpace(command) == "":
		return errors.New("There is no command")
	case h.shell != nil:
		return errors.New("A command runs already")
	case h.closed:
		return errors.New("The session is closed")
	}
	if err := h.launch(); err != nil { // it gets the result
		return err
	}
	r := &Row{Shell: &Shell{Command: command, Running: true}}
	var cmd *shell.Command
	cmd, err := shell.Start(claude.Shell(), command, h.setup.Cwd, h.env(),
		func() { h.shellChanged(r) },
		func(code int) { h.shellDone(r, code) })
	if err != nil {
		return err
	}
	h.shell, h.shellRow = cmd, h.add(r)
	h.Changed()
	return nil
}

func (h *Session) shellChanged(r *Row) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.shell == nil || h.shellRow != r {
		return
	}
	out, hidden := h.shell.Text(shellLines), h.shell.Hidden()
	if out != r.Shell.Out || hidden != r.Shell.Hidden {
		r.Shell.Out, r.Shell.Hidden = out, hidden
		r.Seq = h.touch()
	}
}

func (h *Session) shellDone(r *Row, code int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.shell == nil || h.shellRow != r {
		return
	}
	*r.Shell = Shell{Command: r.Shell.Command, Out: h.shell.Text(0)}
	switch code {
	case 0:
	case -1, 130:
		r.Shell.Err = "Stopped"
	default:
		r.Shell.Err = fmt.Sprintf("Exit code %d", code)
	}
	h.shell, h.shellRow = nil, nil
	if !h.closed && r.N < len(h.rows) && h.rows[r.N] == r { // else /clear came between
		r.Seq = h.touch()
	}
	h.s.ShellResult(r.Shell.Command, r.Shell.Out, r.Shell.Err, claude.RespondsToShell(h.setup.Account))
	h.Changed()
}
