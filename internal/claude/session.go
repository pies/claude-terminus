package claude

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// View shows a session's conversation and hears when its state changes.
type View interface {
	// AssistantText is a message of Claude's: called again with more as it streams in, until
	// it is whole (a later part of it may still follow).
	AssistantText(id, text string, whole bool)
	ToolCall(a *Activity)
	ToolDone(a *Activity)
	// Ask shows a permission request or a question; Settled says it was answered or withdrawn.
	Ask(p *Permission)
	Settled(p *Permission)
	Note(text string, isError bool)
	// Reset is a new conversation in the same process (/clear).
	Reset()
	Changed()
	// Finished is the end of a turn. Failed is its end with an error.
	Finished()
	Failed()
}

// Permission is something Claude waits for: leave to use a tool, or an answer.
type Permission struct {
	ID      string
	Req     *Request
	Open    bool
	Verdict string // how it was settled, for the card
}

// IsQuestion says whether Claude asks something, rather than for a permission.
func (p *Permission) IsQuestion() bool { return p.Req.ToolName == "AskUserQuestion" }

// CanAllow is for what can be allowed without reading it here: not a question or a plan.
func (p *Permission) CanAllow() bool { return !p.IsQuestion() && p.Req.ToolName != "ExitPlanMode" }

// Name is the tool's name as Claude Code shows it.
func (p *Permission) Name() string {
	if p.Req.DisplayName != "" {
		return p.Req.DisplayName
	}
	return p.Req.ToolName
}

// Detail is "Bash: npm test".
func (p *Permission) Detail() string {
	detail := ParseArgs(p.Req.Input).First("command", "file_path", "url", "pattern")
	if detail == "" {
		return p.Req.ToolName
	}
	if r := []rune(detail); len(r) > 400 {
		detail = string(r[:400]) + "…"
	}
	return p.Req.ToolName + ": " + detail
}

// Task is something that runs in the background.
type Task struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// Agent is a running subagent.
type Agent struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Text       string `json:"text"`
	Background bool   `json:"background,omitempty"`
	ToolUseID  string `json:"tool,omitempty"` // of the Agent call that started it
}

// Todo is an item of a to-do list.
type Todo struct {
	ID      string `json:"id"`
	Subject string `json:"subject"`
	Active  string `json:"active,omitempty"`
	Status  string `json:"status"`
}

// Step is where a to-do list is.
type Step struct {
	Done, Step, Count int
	Current           string
}

// Sender is where a session's messages go: a Process.
type Sender interface{ Send(v any) }

// Far is a session in a server, of which another Session is a copy: what the user does goes there,
// and what comes of it comes back as changes to the copy.
type Far interface {
	Do(do, text string) // "interrupt", "background", "stop-task", "mode", "model", "rename", "thinking"
	Query(subtype string, fields map[string]any, f func(json.RawMessage, error))
	Prompt(text string, images []Image)
	Settle(p *Permission, do, message string, always bool, answers map[string]string) // "allow", "deny", "answer"
}

// Copied sets what a copy cannot count itself.
func (s *Session) Copied(tokens int, waits bool) {
	s.oldTokens = tokens
	clear(s.waits)
	if waits {
		s.waits[""] = ""
	}
}

// Session is the state of a conversation, kept from Claude Code's messages. All of it is
// used from one goroutine (the interface's).
type Session struct {
	Note       string // goes with the next prompt, for Claude only
	NoThinking bool   // the user turned thinking off (Alt+T)
	ID         string
	Cwd        string
	Title      string
	Color      string // of the prompt; "" or "default": none
	View       View
	Out        Sender // nil while claude is not running
	Far        Far    // set when claude runs in a server, and this is a copy

	// OnLimits gets the account's usage limits whenever Claude Code reports them.
	OnLimits func([]Limit)

	Busy        bool
	Compacting  bool
	Interrupted bool   // the last turn was stopped by the user
	Error       string // what the last turn ended with
	Retry       string // "Retrying 2/10", while it does
	Mode        string
	Model       string // the model's id
	ContextUsed int
	ContextSize int
	Turns       int
	Commands    []Command
	Models      []ModelInfo
	Pending     []*Permission
	Background  []Task
	Agents      []Agent
	Todos       map[string][]Todo // "" the session's own list, else an agent's id

	tokens    map[string]int // by message id
	oldTokens int            // of earlier runs
	tools     map[string]*Activity
	subTools  map[string]subTool
	text      map[string]string // of messages streaming in
	current   string            // the message streaming in
	partial   string            // the same while a text of it does
	unread    bool              // Claude was busy when the last prompt was sent
	waits     map[string]string // task Claude waits for -> the tool call that started it
	monitors  map[string]bool   // tasks started by the Monitor tool
	nextID    int
	answers   map[string]func(json.RawMessage, error) // to Query
	asked     bool                                    // for a title
	lastText  string
	answered  bool // lastText is Claude's, not a message of Claude Code's own
}

type subTool struct {
	agent string
	block Block
}

func NewSession(id, cwd string, view View) *Session {
	s := &Session{ID: id, Cwd: cwd, View: view}
	s.forget()
	return s
}

// forget what belongs to a conversation.
func (s *Session) forget() {
	s.Todos, s.tokens, s.oldTokens = map[string][]Todo{}, map[string]int{}, 0
	s.tools, s.subTools, s.text = map[string]*Activity{}, map[string]subTool{}, map[string]string{}
	s.waits, s.monitors = map[string]string{}, map[string]bool{}
	s.Turns, s.ContextUsed, s.current, s.partial, s.asked = 0, 0, "", "", false
}

// --- sending -----------------------------------------------------------------------

// Started is called with the new process.
func (s *Session) Started(out Sender) {
	s.Out, s.Busy, s.Error, s.Compacting = out, false, "", false
	s.Background, s.Agents, s.Pending = nil, nil, nil
	s.waits, s.unread = map[string]string{}, false
	out.Send(map[string]any{"type": "control_request", "request_id": "init",
		"request": map[string]any{"subtype": "initialize"}})
}

// Stopped is called when the process has ended.
func (s *Session) Stopped() {
	s.endText()
	s.Out, s.Busy, s.Compacting, s.Retry = nil, false, false, ""
	for _, p := range slices.Clone(s.Pending) {
		s.settle(p, "Not answered")
	}
	s.Background, s.Agents = nil, nil
	s.waits, s.unread = map[string]string{}, false
	waiting := s.answers
	s.answers = nil
	for _, f := range waiting {
		f(nil, errStopped)
	}
}

var errStopped = errors.New("The session is not running")

// Query asks Claude Code for something; f gets the answer.
func (s *Session) Query(subtype string, fields map[string]any, f func(json.RawMessage, error)) {
	if s.Far != nil {
		s.Far.Query(subtype, fields, f)
		return
	}
	if s.Out == nil {
		f(nil, errStopped)
		return
	}
	if s.answers == nil {
		s.answers = map[string]func(json.RawMessage, error){}
	}
	s.answers[fmt.Sprintf("%s-%d", subtype, s.nextID+1)] = f
	s.control(subtype, fields)
}

func (s *Session) control(subtype string, fields map[string]any) {
	if s.Out == nil {
		return
	}
	req := map[string]any{"subtype": subtype}
	for k, v := range fields {
		req[k] = v
	}
	s.nextID++
	s.Out.Send(map[string]any{"type": "control_request", "request_id": fmt.Sprintf("%s-%d", subtype, s.nextID), "request": req})
}

// Image is a picture to send with a prompt.
type Image struct{ MediaType, Data string }

// Prompt sends a message to Claude.
func (s *Session) Prompt(text string, images []Image) {
	if s.Far != nil {
		s.Far.Prompt(text, images)
		return
	}
	if s.Out == nil {
		return
	}
	note := s.Note
	s.Note = ""
	var content any = text
	if len(images) > 0 || note != "" {
		var blocks []Block
		for _, i := range images {
			blocks = append(blocks, Block{Type: "image", Source: &ImageSource{"base64", i.MediaType, i.Data}})
		}
		if text != "" {
			blocks = append(blocks, Block{Type: "text", Text: text})
		}
		if note != "" { // in a part of its own, which the history leaves out (promptText)
			blocks = append(blocks, Block{Type: "text", Text: note})
		}
		content = blocks
	}
	s.Out.Send(userMessage(content))
	if s.Busy && !strings.HasPrefix(text, "/") {
		// Claude reads it after the current step: what runs needn't keep it from that.
		s.unread = true
		s.ToBackground()
	}
	s.Busy, s.Error, s.Interrupted = true, "", false
	s.Turns++
	// In this mode Claude Code names no session by itself.
	if s.Title == "" && !s.asked && text != "" && !strings.HasPrefix(text, "/") {
		s.asked = true
		if r := []rune(text); len(r) > 2000 {
			text = string(r[:2000])
		}
		s.control("generate_session_title", map[string]any{"description": text, "persist": true})
	}
	s.View.Changed()
}

// Tell gives Claude a note while it works, which it reads after the current step. Unlike a prompt, it
// starts no turn of its own, as long as a step is sure to follow: as when a tool was just called.
func (s *Session) Tell(note string) {
	if s.Out != nil {
		s.Out.Send(userMessage([]Block{{Type: "text", Text: note}}))
	}
}

func userMessage(content any) map[string]any {
	return map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": content}}
}

const shellOutput = 30_000 // characters of a ! command's output that Claude gets

// ShellResult gives Claude a ! command and what it showed. Whether it answers is Claude
// Code's setting.
func (s *Session) ShellResult(command, out, errText string, answer bool) {
	if s.Out == nil {
		return
	}
	if r := []rune(out); len(r) > shellOutput {
		out = string(r[:shellOutput]) + "\n… (cut)"
	}
	msg := userMessage(fmt.Sprintf("<bash-input>%s</bash-input>\n<bash-stdout>%s</bash-stdout><bash-stderr>%s</bash-stderr>",
		command, out, errText))
	if !answer {
		msg["shouldQuery"] = false
	}
	s.Out.Send(msg)
	s.Busy = s.Busy || answer
	s.View.Changed()
}

func (s *Session) Interrupt() {
	if s.Far != nil {
		s.Far.Do("interrupt", "")
		return
	}
	if s.Busy {
		s.control("interrupt", nil)
	}
}

// Waits says whether Claude waits for a command or an agent, which ToBackground lets go on
// in the background while Claude continues.
func (s *Session) Waits() bool { return len(s.waits) > 0 }

func (s *Session) ToBackground() {
	switch {
	case !s.Waits():
	case s.Far != nil:
		s.Far.Do("background", "")
	default:
		s.control("background_tasks", nil)
	}
}

func (s *Session) StopTask(id string) {
	if s.Far != nil {
		s.Far.Do("stop-task", id)
		return
	}
	s.control("stop_task", map[string]any{"task_id": id})
}

var modeCycle = []string{"default", "acceptEdits", "plan", "auto"} // like Shift+Tab in the terminal

func (s *Session) CycleMode() {
	i := max(0, slices.Index(modeCycle, s.Mode))
	s.SetMode(modeCycle[(i+1)%len(modeCycle)])
}

func (s *Session) SetMode(mode string) {
	s.Mode = mode
	if s.Far != nil {
		s.Far.Do("mode", mode)
		s.View.Changed()
		return
	}
	s.control("set_permission_mode", map[string]any{"mode": s.Mode})
	s.View.Changed()
}

// SetModel switches this session's model, without a restart.
func (s *Session) SetModel(m ModelInfo) {
	if s.Far != nil {
		s.Far.Do("model", m.Value)
		return
	}
	s.control("set_model", map[string]any{"model": m.Value})
	if m.ResolvedModel != "" {
		s.Model = m.ResolvedModel
	}
	s.ContextSize = 0
	s.control("get_context_usage", nil)
	s.View.Changed()
}

// SetThinking turns Claude's thinking on (as the model has it by default) or off.
func (s *Session) SetThinking(on bool) {
	s.NoThinking = !on
	if s.Far != nil {
		s.Far.Do("thinking", map[bool]string{true: "on", false: "off"}[on])
		s.View.Changed()
		return
	}
	var max any // null: the default
	if !on {
		max = 0
	}
	s.control("set_max_thinking_tokens", map[string]any{"max_thinking_tokens": max})
	s.View.Changed()
}

// AlwaysThinks is true when the session's model can't have its thinking turned off.
func (s *Session) AlwaysThinks() bool {
	for _, m := range s.Models {
		if m.ResolvedModel == s.Model && m.ThinkingOff != nil {
			return !*m.ThinkingOff
		}
	}
	return false
}

func (s *Session) Rename(title string) {
	s.Title = title
	if s.Far != nil {
		s.Far.Do("rename", title)
		s.View.Changed()
		return
	}
	s.control("rename_session", map[string]any{"title": title, "source": "host"})
	s.View.Changed()
}

// --- permissions -------------------------------------------------------------------

func (s *Session) respond(p *Permission, response map[string]any, verdict string) {
	if !p.Open {
		return
	}
	if s.Out != nil {
		s.Out.Send(map[string]any{"type": "control_response", "response": map[string]any{
			"subtype": "success", "request_id": p.ID, "response": response}})
	}
	s.settle(p, verdict)
	s.View.Changed()
}

func (s *Session) settle(p *Permission, verdict string) {
	p.Open, p.Verdict = false, verdict
	s.Pending = slices.DeleteFunc(s.Pending, func(o *Permission) bool { return o == p })
	s.View.Settled(p)
}

// Allow grants a permission; always with the rule Claude Code suggests for the next times.
func (s *Session) Allow(p *Permission, always bool) {
	if s.Far != nil {
		s.Far.Settle(p, "allow", "", always, nil)
		return
	}
	input := p.Req.Input
	if len(input) == 0 {
		input = json.RawMessage("{}")
	}
	r := map[string]any{"behavior": "allow", "updatedInput": input}
	verdict := "Allowed"
	if always {
		r["updatedPermissions"] = p.Req.Suggestions
		verdict = "Allowed (always)"
	}
	s.respond(p, r, verdict)
}

// Deny refuses it; the message is what Claude is told.
func (s *Session) Deny(p *Permission, message string) {
	if s.Far != nil {
		s.Far.Settle(p, "deny", message, false, nil)
		return
	}
	if message == "" {
		message = "The user denied this."
	}
	s.respond(p, map[string]any{"behavior": "deny", "message": message}, "Denied")
}

// Answer a question: answers by the question's text.
func (s *Session) Answer(p *Permission, answers map[string]string) {
	if s.Far != nil {
		s.Far.Settle(p, "answer", "", false, answers)
		return
	}
	input := ParseArgs(p.Req.Input)
	input["answers"] = answers
	s.respond(p, map[string]any{"behavior": "allow", "updatedInput": input}, "Answered")
}

// WaitingText is what Claude waits for, or "".
func (s *Session) WaitingText() string {
	if len(s.Pending) == 0 {
		return ""
	}
	if s.Pending[0].IsQuestion() {
		return "There is a question for you"
	}
	return "Needs your permission to use " + s.Pending[0].Name()
}

// --- state for the interface --------------------------------------------------------

// State is "waiting", "working", "error", "idle", or "" when claude is not running.
func (s *Session) State() string {
	switch {
	case s.Out == nil:
		return ""
	case len(s.Pending) > 0:
		return "waiting"
	case s.Busy:
		return "working"
	case s.Error != "":
		return "error"
	}
	return "idle"
}

// Tokens used by the session's model calls.
func (s *Session) Tokens() int {
	n := s.oldTokens
	for _, t := range s.tokens {
		n += t
	}
	return n
}

// ContextWindow is the size Claude Code reported, until then a guess.
func (s *Session) ContextWindow() int {
	if s.ContextSize > 0 {
		return s.ContextSize
	}
	if s.ContextUsed > 200_000 || strings.Contains(s.Model, "[1m]") {
		return 1_000_000
	}
	return 200_000
}

// ModelName is "Opus 5.5" for claude-opus-5-5.
func ModelName(id string) string {
	if m := modelID.FindStringSubmatch(id); m != nil {
		return strings.ToUpper(m[1][:1]) + m[1][1:] + " " + m[2] + "." + m[3]
	}
	return strings.TrimPrefix(id, "claude-")
}

var modelID = regexp.MustCompile(`^(?:claude-)?([a-z]+)-(\d+)-(\d+)`)

// StepOf is where a to-do list ("" the session's own, else an agent's) is, or nil.
func (s *Session) StepOf(agent string) *Step {
	todos := s.Todos[agent]
	if len(todos) == 0 {
		return nil
	}
	st := &Step{Count: len(todos)}
	for _, t := range todos {
		if t.Status == "completed" {
			st.Done++
		} else if t.Status == "in_progress" && st.Current == "" {
			st.Current = t.Active
			if st.Current == "" {
				st.Current = t.Subject
			}
		}
	}
	st.Step = st.Done
	if st.Current != "" {
		st.Step++
	}
	st.Step = min(st.Count, max(1, st.Step))
	return st
}

// BackgroundText is "1 agent, 2 shells", or "".
func (s *Session) BackgroundText() string {
	counts := map[string]int{}
	if n := len(s.Agents); n > 0 {
		counts["agent"] = n
	}
	for _, t := range s.Background {
		counts[t.Kind]++
	}
	var parts []string
	for _, k := range []string{"agent", "monitor", "shell", "task", "workflow"} {
		if n := counts[k]; n == 1 {
			parts = append(parts, "1 "+k)
		} else if n > 1 {
			parts = append(parts, fmt.Sprintf("%d %ss", n, k))
		}
	}
	return strings.Join(parts, ", ")
}

// --- messages from claude -----------------------------------------------------------

func (s *Session) Handle(m *Message) {
	switch m.Type {
	case "system":
		s.system(m)
	case "stream_event":
		if m.Event != nil {
			s.stream(m)
		}
	case "assistant":
		if m.Message != nil {
			s.assistant(m)
		}
	case "user":
		if m.Message != nil {
			s.results(m)
		}
	case "rate_limit_event":
		if limits := RateLimits(m.RateLimitInfo); len(limits) > 0 && s.OnLimits != nil {
			s.OnLimits(limits)
		}
	case "conversation_reset":
		s.forget()
		s.Title, s.Error = "", ""
		s.View.Reset()
		s.View.Changed()
	case "control_request":
		s.request(m)
	case "control_cancel_request":
		for _, p := range slices.Clone(s.Pending) {
			if p.ID == m.RequestID {
				s.settle(p, "No longer needed")
			}
		}
		s.View.Changed()
	case "control_response":
		if m.Response != nil {
			s.response(m.Response)
		}
	case "result":
		s.result(m)
	}
}

func (s *Session) system(m *Message) {
	switch m.Subtype {
	case "init":
		if m.SessionID != "" {
			s.ID = m.SessionID
		}
		if m.Cwd != "" {
			s.Cwd = m.Cwd
		}
		if m.PermissionMode != "" {
			s.Mode = m.PermissionMode
		}
		if m.Model != "" {
			s.Model = m.Model
		}
	case "status":
		if m.PermissionMode != "" {
			s.Mode = m.PermissionMode
		}
		if m.Status == "compacting" {
			s.Compacting, s.Busy = true, true
		} else {
			s.Compacting = false
		}
	case "session_title_changed":
		s.Title = m.Title
	case "compact_boundary":
		s.Compacting = false
		s.View.Note("Conversation compacted", false)
	case "local_command_output":
		if text := strings.TrimSpace(m.Content); text != "" {
			s.nextID++
			s.View.AssistantText("local-"+strconv.Itoa(s.nextID), text, true)
		}
	case "model_fallback":
		s.View.Note(m.Content, false)
	case "api_retry":
		s.Retry = fmt.Sprintf("Claude's API did not answer: retrying (%d of %d)", m.Attempt, m.MaxRetries)
	case "task_started", "task_updated", "task_notification", "background_tasks_changed":
		s.task(m)
	default:
		return
	}
	s.View.Changed()
}

func (s *Session) task(m *Message) {
	agent := slices.IndexFunc(s.Agents, func(a Agent) bool { return a.ID == m.TaskID })
	dropAgent := func() {
		if agent >= 0 {
			s.Agents = slices.Delete(s.Agents, agent, agent+1)
			delete(s.Todos, m.TaskID)
		}
	}
	switch m.Subtype {
	case "task_started":
		if a := s.tools[m.ToolUseID]; a != nil && a.Name == "Monitor" {
			s.monitors[m.TaskID] = true
		}
		waited := m.IsBackgrounded != nil && !*m.IsBackgrounded
		if waited {
			s.waits[m.TaskID] = m.ToolUseID
			if s.unread { // it was about to start this
				s.ToBackground()
			}
		}
		if m.TaskType == "local_agent" && agent < 0 {
			kind := m.SubagentType
			if kind == "" {
				kind = "agent"
			}
			s.Agents = append(s.Agents, Agent{m.TaskID, kind, m.Description, !waited, m.ToolUseID})
		}
	case "task_updated":
		if m.Patch == nil {
			return
		}
		if m.Patch.IsBackgrounded {
			delete(s.waits, m.TaskID)
			if agent >= 0 {
				s.Agents[agent].Background = true
			}
		}
		if slices.Contains([]string{"completed", "failed", "killed", "stopped"}, m.Patch.Status) {
			delete(s.waits, m.TaskID)
			dropAgent()
		}
	case "task_notification":
		delete(s.waits, m.TaskID)
		dropAgent()
	case "background_tasks_changed":
		kinds := map[string]string{"local_bash": "shell", "local_script": "shell", "local_workflow": "workflow"}
		s.Background = nil
		for _, t := range m.Tasks {
			if t.Type == "local_agent" {
				continue // among the agents
			}
			kind := kinds[t.Type]
			if s.monitors[t.ID] || strings.Contains(t.Type, "monitor") {
				kind = "monitor"
			} else if kind == "" {
				kind = "task"
			}
			s.Background = append(s.Background, Task{t.ID, kind, t.Description})
		}
	}
}

func (s *Session) count(id string, u *Usage) {
	if id != "" && u != nil {
		s.tokens[id] = max(s.tokens[id], u.Total())
	}
}

func (s *Session) stream(m *Message) {
	ev := m.Event
	if m.ParentToolUseID != "" {
		return // a subagent's own messages
	}
	switch ev.Type {
	case "message_start":
		if ev.Message == nil {
			return
		}
		s.endText()
		s.current, s.Retry = ev.Message.ID, ""
		s.Busy = true // also when Claude goes on by itself, e.g. after a background task
		if u := ev.Message.Usage; u != nil && u.Context() > 0 {
			s.ContextUsed = u.Context()
			s.count(s.current, u)
		}
		s.View.Changed()
	case "content_block_start":
		// A message's text blocks are shown as one text.
		if b := ev.ContentBlock; b != nil && b.Type == "text" && s.text[s.current] != "" {
			s.text[s.current] += "\n\n"
		}
	case "content_block_delta":
		if ev.Delta != nil && ev.Delta.Type == "text_delta" && s.current != "" {
			s.text[s.current] += ev.Delta.Text
			s.partial = s.current
			s.View.AssistantText(s.current, s.text[s.current], false)
		}
	case "content_block_stop":
		s.endText()
	case "message_delta":
		if ev.Usage != nil {
			s.tokens[s.current] = max(s.tokens[s.current], s.ContextUsed+ev.Usage.Output)
		}
	}
}

// endText is called when no more of a text comes, also because Claude was stopped.
func (s *Session) endText() {
	if id := s.partial; id != "" {
		s.partial = ""
		s.View.AssistantText(id, s.text[id], true)
	}
}

func (s *Session) assistant(m *Message) {
	msg := m.Message
	s.count(msg.ID, msg.Usage)
	if m.ParentToolUseID != "" {
		for _, b := range msg.Content.Blocks {
			if b.Type == "tool_use" && isTodoTool(b.Name) {
				s.subTools[b.ID] = subTool{m.AgentID, b}
			}
		}
		return
	}
	// Claude Code sends a message once per block: its text may have streamed in already.
	if text := msg.Content.Text("\n\n"); strings.TrimSpace(text) != "" {
		s.lastText, s.answered = text, msg.Model != "<synthetic>"
		if len(text) > len(s.text[msg.ID]) {
			s.text[msg.ID] = text
			s.partial = ""
			s.View.AssistantText(msg.ID, text, true)
		}
	}
	s.endText()
	for _, b := range msg.Content.Blocks {
		if b.Type == "tool_use" && s.tools[b.ID] == nil {
			a := newActivity(b, time.Now())
			s.tools[b.ID] = a
			s.View.ToolCall(a)
		}
	}
}

func (s *Session) results(m *Message) {
	for _, b := range m.Message.Content.Blocks {
		if b.Type != "tool_result" {
			continue
		}
		if t, ok := s.subTools[b.ToolUseID]; ok {
			delete(s.subTools, b.ToolUseID)
			if !b.IsError {
				s.todo(t.agent, t.block.Name, ParseArgs(t.block.Input), m.ToolUseResult)
			}
			continue
		}
		s.unread = s.unread && m.ParentToolUseID != "" // an agent's step is none of Claude's
		for task, tool := range s.waits {
			if tool == b.ToolUseID {
				delete(s.waits, task)
			}
		}
		a := s.tools[b.ToolUseID]
		if a == nil || m.ParentToolUseID != "" {
			continue
		}
		a.finish(b, m.ToolUseResult)
		if !a.Error && isTodoTool(a.Name) {
			s.todo("", a.Name, a.Input, m.ToolUseResult)
		}
		s.View.ToolDone(a)
	}
	s.View.Changed()
}

func isTodoTool(name string) bool {
	return name == "TodoWrite" || name == "TaskCreate" || name == "TaskUpdate"
}

// todo follows a to-do list through the calls that change it.
func (s *Session) todo(agent, tool string, in Args, result json.RawMessage) {
	todos := s.Todos[agent]
	str := func(v any) string {
		switch v := v.(type) {
		case string:
			return v
		case float64:
			return strconv.FormatFloat(v, 'f', -1, 64)
		}
		return ""
	}
	switch tool {
	case "TodoWrite":
		list, ok := in["todos"].([]any)
		if !ok {
			return
		}
		todos = nil
		for i, v := range list {
			t, _ := v.(map[string]any)
			todos = append(todos, Todo{strconv.Itoa(i), str(t["content"]), str(t["activeForm"]), str(t["status"])})
		}
	case "TaskCreate":
		var r struct {
			Task struct {
				ID any `json:"id"`
			} `json:"task"`
		}
		decode(result, &r)
		id := str(r.Task.ID)
		if id == "" {
			return
		}
		todos = append(todos, Todo{id, in.Str("subject"), in.Str("activeForm"), "pending"})
	case "TaskUpdate":
		i := slices.IndexFunc(todos, func(t Todo) bool { return t.ID == str(in["taskId"]) })
		if i < 0 {
			return
		}
		if in.Str("status") == "deleted" {
			todos = slices.Delete(todos, i, i+1)
			break
		}
		t := &todos[i]
		for _, f := range []struct {
			to  *string
			key string
		}{{&t.Subject, "subject"}, {&t.Active, "activeForm"}, {&t.Status, "status"}} {
			if v := in.Str(f.key); v != "" {
				*f.to = v
			}
		}
	}
	s.Todos[agent] = todos
}

func (s *Session) request(m *Message) {
	if m.Request == nil {
		return
	}
	if m.Request.Subtype != "can_use_tool" { // say so, so that claude does not wait
		if s.Out != nil {
			s.Out.Send(map[string]any{"type": "control_response", "response": map[string]any{
				"subtype": "error", "request_id": m.RequestID,
				"error": "Unsupported request: " + m.Request.Subtype}})
		}
		return
	}
	p := &Permission{ID: m.RequestID, Req: m.Request, Open: true}
	s.Pending = append(s.Pending, p)
	s.View.Ask(p)
	s.View.Changed()
}

func (s *Session) response(r *ControlResponse) {
	if f := s.answers[r.RequestID]; f != nil {
		delete(s.answers, r.RequestID)
		if r.Subtype == "error" {
			f(nil, errors.New(r.Error))
		} else {
			f(r.Response, nil)
		}
		return
	}
	kind, _, _ := strings.Cut(r.RequestID, "-")
	if r.Subtype == "error" {
		// A title, or the list of commands, is not worth a line in the conversation.
		if kind != "init" && kind != "generate_session_title" && kind != "rename_session" && kind != "get_context_usage" {
			s.View.Note("Claude Code: "+r.Error, true)
		}
		return
	}
	switch kind {
	case "init":
		var info InitInfo
		decode(r.Response, &info)
		if len(info.Commands) > 0 {
			s.Commands = info.Commands
		}
		if len(info.Models) > 0 {
			s.Models = info.Models
		}
		if info.PermissionMode != "" {
			s.Mode = info.PermissionMode
		}
		s.control("get_context_usage", nil)
	case "get_context_usage":
		var u struct {
			Max   int    `json:"rawMaxTokens"`
			Model string `json:"model"`
		}
		if decode(r.Response, &u); u.Max > 0 {
			s.ContextSize = u.Max
		}
		// It is named nowhere else before the first answer; after a set_model it still names
		// the old model until the next turn.
		if u.Model != "" && s.Model == "" {
			s.Model = u.Model
		}
	case "generate_session_title":
		var t struct{ Title string }
		if decode(r.Response, &t); t.Title != "" {
			s.Title = t.Title
		}
	}
	s.View.Changed()
}

func (s *Session) result(m *Message) {
	s.Compacting, s.Retry = false, ""
	s.Busy = m.QueuedTurns > 0
	s.waits, s.unread = map[string]string{}, false
	size := m.ModelUsage[s.Model].ContextWindow
	if size == 0 {
		for _, u := range m.ModelUsage {
			size = max(size, u.ContextWindow)
		}
	}
	if size > 0 {
		s.ContextSize = size
	}
	s.endText()
	clear(s.text)
	failed := m.IsError || m.Subtype != "success" && m.Subtype != ""
	same := m.Result != "" && strings.TrimSpace(m.Result) == strings.TrimSpace(s.lastText)
	if failed {
		slog.Info("a turn ended with an error", "subtype", m.Subtype, "is_error", m.IsError, "reason", m.TerminalReason, "errors", len(m.Errors), "answer", same && s.answered)
	}
	if same && s.answered { // Claude's whole answer is there: nothing was stopped, whatever the flag says
		failed = false
	}
	s.lastText, s.answered = "", false
	switch {
	case strings.HasPrefix(m.TerminalReason, "aborted"):
		s.Interrupted = true
		s.View.Note("Interrupted", false)
	case failed:
		s.Error = m.Result
		if s.Error == "" {
			for _, e := range m.Errors {
				s.Error = strings.TrimPrefix(s.Error+"; "+fmt.Sprint(e), "; ")
			}
		}
		if s.Error == "" {
			s.Error = strings.ReplaceAll(m.Subtype, "_", " ")
		}
		if same { // Claude Code said it in a message already
			s.View.Note("Stopped", true)
		} else {
			s.View.Note("Stopped: "+s.Error, true)
		}
		s.View.Changed()
		s.View.Failed()
		return
	}
	s.View.Changed()
	if !s.Busy {
		s.View.Finished()
	}
}
