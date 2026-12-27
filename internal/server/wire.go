// Package server keeps Claude sessions running without a window, and lets several clients (the
// desktop app, a phone) show and drive the same ones. It knows nothing of the user interface.
//
// A conversation is a list of rows. Each row, and the session's state, has the number of its
// last change; a client says the last number it has and gets all that changed since. So the first
// look, what streams in, a slow connection and one that was lost are all the same thing.
//
// Client and server send each other JSON, one message a line.
package server

import (
	"encoding/json"

	"claude-terminus/internal/claude"
)

// Protocol is the version of what is sent. A client and a server of different ones don't talk.
const Protocol = 1

// Row is one part of a conversation. One of its last fields is set.
type Row struct {
	N       int               `json:"n"`   // its place, from 0
	Seq     int64             `json:"seq"` // its last change
	Prompt  *Prompt           `json:"prompt,omitempty"`
	Text    *Text             `json:"text,omitempty"`
	Tool    *claude.Activity  `json:"tool,omitempty"`
	Shell   *claude.ShellItem `json:"shell,omitempty"`
	Request *Request          `json:"request,omitempty"`
	Note    *Note             `json:"note,omitempty"`
}

// Prompt is a message of the user's. Key is the client's own name for it: sent twice, as the
// connection was lost before the answer came, it is still one prompt.
type Prompt struct {
	Key    string   `json:"key,omitempty"`
	Text   string   `json:"text"`
	Images []string `json:"images,omitempty"` // base64
}

// Text is a message of Claude's. More of it may come until it is Whole.
type Text struct {
	Text  string `json:"text"`
	Time  string `json:"time,omitempty"`
	Whole bool   `json:"whole"`
}

// Request is a permission or an answer Claude waits for, while it is Open.
type Request struct {
	ID      string          `json:"id"`
	Tool    string          `json:"tool"`
	Name    string          `json:"name"`
	About   string          `json:"about,omitempty"`
	Input   json.RawMessage `json:"input,omitempty"`
	Always  bool            `json:"always"` // it can be allowed for the next times too
	Open    bool            `json:"open"`
	Verdict string          `json:"verdict,omitempty"`
}

type Note struct {
	Text  string `json:"text"`
	Error bool   `json:"error,omitempty"`
}

// State is all of a session but its rows.
type State struct {
	Key         string         `json:"key"` // names the session here; its ID changes with /clear
	ID          string         `json:"id"`
	Cwd         string         `json:"cwd"`
	Account     string         `json:"account,omitempty"`
	Title       string         `json:"title,omitempty"`
	Color       string         `json:"color,omitempty"`
	State       string         `json:"state"` // claude.Session.State
	Waiting     string         `json:"waiting,omitempty"`
	Compacting  bool           `json:"compacting,omitempty"`
	Retry       string         `json:"retry,omitempty"`
	Error       string         `json:"error,omitempty"`
	Mode        string         `json:"mode,omitempty"`
	Model       string         `json:"model,omitempty"`
	NoThinking  bool           `json:"noThinking,omitempty"`
	Context     int            `json:"context"`
	ContextSize int            `json:"contextSize"`
	Tokens      int            `json:"tokens"`
	Waits       bool           `json:"waits,omitempty"` // for something that can go to the background
	Background  []claude.Task  `json:"background,omitempty"`
	Agents      []claude.Agent `json:"agents,omitempty"`
	Todos       []claude.Todo  `json:"todos,omitempty"`
	Ended       int            `json:"ended"` // turns that ended while the server ran: one more is news
}

// Choices are what the user can pick from. They hardly change, and are long.
type Choices struct {
	Commands []claude.Command   `json:"commands"`
	Models   []claude.ModelInfo `json:"models"`
}

// Update is what changed in a session since a number. With another Epoch than the client has,
// it is a new conversation (/clear): what was shown goes.
type Update struct {
	Key     string   `json:"key"`
	Epoch   int64    `json:"epoch"`
	Seq     int64    `json:"seq"`
	Rows    []*Row   `json:"rows,omitempty"`
	State   *State   `json:"state,omitempty"`
	Choices *Choices `json:"choices,omitempty"`
}

// Call is what a client asks for. The fields used depend on Do.
type Call struct {
	ID       int64             `json:"id"` // the answer has it
	Do       string            `json:"do"`
	Protocol int               `json:"protocol,omitempty"` // hello
	Key      string            `json:"key,omitempty"`      // the session
	Epoch    int64             `json:"epoch,omitempty"`    // watch: what the client has
	Seq      int64             `json:"seq,omitempty"`
	Open     *Open             `json:"open,omitempty"`
	Prompt   *Prompt           `json:"prompt,omitempty"`
	Media    []string          `json:"media,omitempty"` // the types of the prompt's images
	Request  string            `json:"request,omitempty"`
	Always   bool              `json:"always,omitempty"`
	Text     string            `json:"text,omitempty"` // a reason, title, mode, model or task
	Answers  map[string]string `json:"answers,omitempty"`
}

// Open says which session to open: one there is, or a new one.
type Open struct {
	ID      string `json:"id"`
	Cwd     string `json:"cwd"`
	Account string `json:"account,omitempty"`
	Model   string `json:"model,omitempty"`
	Mode    string `json:"mode,omitempty"`
	Resume  bool   `json:"resume,omitempty"`
}

// Reply is a line from the server: the answer to a call, or an update of a watched session.
type Reply struct {
	ID       int64           `json:"id,omitempty"`
	Error    string          `json:"error,omitempty"`
	Protocol int             `json:"protocol,omitempty"`
	Sessions []*State        `json:"sessions,omitempty"`
	Update   json.RawMessage `json:"update,omitempty"`
}
