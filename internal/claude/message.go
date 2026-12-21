// Package claude talks to Claude Code in its structured mode (claude -p with stream-json in
// and out, as the Agent SDK and the IDE extensions use it) and reads its files on disk. It
// knows nothing of the user interface.
package claude

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// Message is one line of Claude Code's output. The fields used depend on Type and Subtype.
type Message struct {
	Type            string          `json:"type"`
	Subtype         string          `json:"subtype"`
	SessionID       string          `json:"session_id"`
	ParentToolUseID string          `json:"parent_tool_use_id"`
	AgentID         string          `json:"agent_id"`
	Message         *APIMessage     `json:"message"`
	Event           *StreamEvent    `json:"event"`
	ToolUseResult   json.RawMessage `json:"tool_use_result"`

	// control_request and control_response
	RequestID string           `json:"request_id"`
	Request   *Request         `json:"request"`
	Response  *ControlResponse `json:"response"`

	// system: init, status
	Cwd            string `json:"cwd"`
	Model          string `json:"model"`
	PermissionMode string `json:"permissionMode"`
	Status         string `json:"status"`
	Content        string `json:"content"` // local_command_output, model_fallback

	// system: tasks
	TaskID         string      `json:"task_id"`
	ToolUseID      string      `json:"tool_use_id"`
	TaskType       string      `json:"task_type"`
	Description    string      `json:"description"`
	SubagentType   string      `json:"subagent_type"`
	IsBackgrounded *bool       `json:"is_backgrounded"`
	Patch          *TaskPatch  `json:"patch"`
	Tasks          []TaskEntry `json:"tasks"`

	// system: api_retry
	Attempt      int `json:"attempt"`
	MaxRetries   int `json:"max_retries"`
	RetryDelayMs int `json:"retry_delay_ms"`

	// system: session_title_changed
	Title string `json:"title"`

	// rate_limit_event: the account's usage limits
	RateLimitInfo json.RawMessage `json:"rate_limit_info"`

	// result
	IsError        bool                  `json:"is_error"`
	Result         string                `json:"result"`
	Errors         []any                 `json:"errors"`
	TerminalReason string                `json:"terminal_reason"`
	ModelUsage     map[string]ModelUsage `json:"modelUsage"`
	QueuedTurns    int                   `json:"queued_turn_count"`
}

type TaskPatch struct {
	Status         string `json:"status"`
	IsBackgrounded bool   `json:"is_backgrounded"`
}

type TaskEntry struct {
	ID          string `json:"task_id"`
	Type        string `json:"task_type"`
	Description string `json:"description"`
}

type ModelUsage struct {
	ContextWindow int `json:"contextWindow"`
}

type APIMessage struct {
	ID      string  `json:"id"`
	Role    string  `json:"role"`
	Model   string  `json:"model"`
	Content Content `json:"content"`
	Usage   *Usage  `json:"usage"`
}

type Usage struct {
	Input      int `json:"input_tokens"`
	Output     int `json:"output_tokens"`
	CacheWrite int `json:"cache_creation_input_tokens"`
	CacheRead  int `json:"cache_read_input_tokens"`
}

// Context is what the model call had in its context window.
func (u *Usage) Context() int { return u.Input + u.CacheWrite + u.CacheRead }

// Total counts every token of the model call.
func (u *Usage) Total() int { return u.Context() + u.Output }

// Content is a message's content: a string, or a list of blocks. IsText says which it was.
type Content struct {
	Blocks []Block
	IsText bool
}

type Block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	ToolUseID string          `json:"tool_use_id,omitempty"`
	IsError   bool            `json:"is_error,omitempty"`
	Content   *Content        `json:"content,omitempty"` // of a tool_result
	Source    *ImageSource    `json:"source,omitempty"`
}

type ImageSource struct {
	Type      string `json:"type"`
	MediaType string `json:"media_type"`
	Data      string `json:"data"`
}

func (c *Content) UnmarshalJSON(data []byte) error {
	*c = Content{}
	var text string
	if json.Unmarshal(data, &text) == nil {
		if string(data) != "null" {
			c.IsText, c.Blocks = true, []Block{{Type: "text", Text: text}}
		}
		return nil
	}
	var raw []json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil // something new: no content rather than no message
	}
	for _, r := range raw {
		var b Block
		if decode(r, &b) == nil {
			c.Blocks = append(c.Blocks, b)
		}
	}
	return nil
}

// Text is the text blocks' text, joined with sep.
func (c Content) Text(sep string) string {
	var parts []string
	for _, b := range c.Blocks {
		if b.Type == "text" && b.Text != "" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, sep)
}

// Images are the image blocks' data (base64).
func (c Content) Images() []string {
	var out []string
	for _, b := range c.Blocks {
		if b.Type == "image" && b.Source != nil && b.Source.Data != "" {
			out = append(out, b.Source.Data)
		}
	}
	return out
}

type StreamEvent struct {
	Type         string      `json:"type"`
	Message      *APIMessage `json:"message"`
	ContentBlock *Block      `json:"content_block"`
	Usage        *Usage      `json:"usage"` // of a message_delta: the final numbers
	Delta        *struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"delta"`
}

// Request is what Claude Code asks of us: a permission, for one.
type Request struct {
	Subtype     string            `json:"subtype"`
	ToolName    string            `json:"tool_name"`
	DisplayName string            `json:"display_name"`
	Description string            `json:"description"`
	Input       json.RawMessage   `json:"input"`
	Suggestions []json.RawMessage `json:"permission_suggestions"`
	ToolUseID   string            `json:"tool_use_id"`
}

type ControlResponse struct {
	Subtype   string          `json:"subtype"`
	RequestID string          `json:"request_id"`
	Error     string          `json:"error"`
	Response  json.RawMessage `json:"response"`
}

// InitInfo is the answer to the initialize request.
type InitInfo struct {
	Commands       []Command   `json:"commands"`
	Models         []ModelInfo `json:"models"`
	PermissionMode string      `json:"current_permission_mode"`
}

type Command struct {
	Name         string `json:"name"`
	Description  string `json:"description"`
	ArgumentHint string `json:"argumentHint"`
}

type ModelInfo struct {
	Value         string `json:"value"`
	ResolvedModel string `json:"resolvedModel"`
	DisplayName   string `json:"displayName"`
	Description   string `json:"description"`
	// ThinkingOff says whether thinking can be turned off; nil when Claude Code doesn't say.
	ThinkingOff *bool `json:"supportsThinkingOff"`
}

// decode is json.Unmarshal, but a field of another type than expected is left empty instead
// of failing the whole value: Claude Code's messages change between versions.
func decode(data []byte, v any) error {
	err := json.Unmarshal(data, v)
	var wrong *json.UnmarshalTypeError
	if errors.As(err, &wrong) {
		return nil
	}
	return err
}

// Args is a tool's input with its strings at hand.
type Args map[string]any

func ParseArgs(raw json.RawMessage) Args {
	var a Args
	if json.Unmarshal(raw, &a) != nil || a == nil {
		a = Args{}
	}
	return a
}

func (a Args) Str(key string) string {
	s, _ := a[key].(string)
	return s
}

// First is the first of these that is a string with something in it.
func (a Args) First(keys ...string) string {
	for _, k := range keys {
		if s := a.Str(k); s != "" {
			return s
		}
	}
	return ""
}

// Lines is the input as "key: value" lines (without lists and objects).
func (a Args) Lines() string {
	var out []string
	for _, k := range slices.Sorted(maps.Keys(a)) {
		switch v := a[k].(type) {
		case string, bool:
			out = append(out, fmt.Sprintf("%s: %v", k, v))
		case float64:
			out = append(out, k+": "+strconv.FormatFloat(v, 'f', -1, 64))
		}
	}
	return strings.Join(out, "\n")
}
