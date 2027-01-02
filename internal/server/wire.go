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
	"time"

	"terminus/internal/claude"
	"terminus/internal/project"
	"terminus/internal/running"
	"terminus/internal/todo"
)

// Protocol is the version of what is sent. A client and a server of different ones don't talk.
const Protocol = 1

// Row is one part of a conversation. One of its last fields is set.
type Row struct {
	N       int              `json:"n"`   // its place, from 0
	Seq     int64            `json:"seq"` // its last change
	Prompt  *Prompt          `json:"prompt,omitempty"`
	Text    *Text            `json:"text,omitempty"`
	Tool    *claude.Activity `json:"tool,omitempty"`
	Shell   *Shell           `json:"shell,omitempty"`
	Request *Request         `json:"request,omitempty"`
	Note    *Note            `json:"note,omitempty"`
	Cut     *Cut             `json:"cut,omitempty"` // it is a light row, without some of it
}

// Prompt is a message of the user's. Key is the client's own name for it: sent twice, as the
// connection was lost before the answer came, it is still one prompt.
type Prompt struct {
	Key    string       `json:"key,omitempty"`
	Text   string       `json:"text"`
	Images []string     `json:"images,omitempty"` // base64
	Side   *claude.Side `json:"side,omitempty"`   // a side session starts with it
}

// Text is a message of Claude's. More of it may come until it is Whole.
type Text struct {
	Text  string `json:"text"`
	Time  string `json:"time,omitempty"`
	Whole bool   `json:"whole"`
}

// Shell is a ! command. While it runs, Out is the end of what it shows, and what a client types
// goes to it; Hidden says that this is a password.
type Shell struct {
	Command string `json:"command"`
	Out     string `json:"out,omitempty"`
	Err     string `json:"err,omitempty"`
	Running bool   `json:"running,omitempty"`
	Hidden  bool   `json:"hidden,omitempty"`
}

// Request is a permission or an answer Claude waits for, while it is Open.
type Request struct {
	ID      string          `json:"id"`
	Tool    string          `json:"tool"`
	Name    string          `json:"name"`
	About   string          `json:"about,omitempty"`
	Input   json.RawMessage `json:"input,omitempty"`
	Open    bool            `json:"open"`
	Verdict string          `json:"verdict,omitempty"`
	// Suggestions are the rules it can be allowed with for the next times too; none: it can't.
	Suggestions []json.RawMessage `json:"suggestions,omitempty"`
}

type Note struct {
	Text  string `json:"text"`
	Error bool   `json:"error,omitempty"`
	Past  int64  `json:"past,omitempty"` // there are earlier messages: what the call "history" gives them for
}

// Past is a part of the conversation before what shows, for the call "history".
type Past struct {
	Rows []*Row `json:"rows,omitempty"` // without places: they are none of the session's
	Past int64  `json:"past,omitempty"` // for the part before it; 0: there is none
}

// State is all of a session but its rows.
type State struct {
	Key         string                   `json:"key"` // names the session here; its ID changes with /clear
	ID          string                   `json:"id"`
	Cwd         string                   `json:"cwd"`
	Account     string                   `json:"account,omitempty"`
	Title       string                   `json:"title,omitempty"`
	Color       string                   `json:"color,omitempty"`
	State       string                   `json:"state"` // claude.Session.State
	Waiting     string                   `json:"waiting,omitempty"`
	Busy        bool                     `json:"busy,omitempty"`
	Interrupted bool                     `json:"interrupted,omitempty"` // the last turn, by the user
	Starting    bool                     `json:"starting,omitempty"`    // claude is being started again
	Compacting  bool                     `json:"compacting,omitempty"`
	Retry       string                   `json:"retry,omitempty"`
	Error       string                   `json:"error,omitempty"`
	Mode        string                   `json:"mode,omitempty"`
	Model       string                   `json:"model,omitempty"`
	NoThinking  bool                     `json:"noThinking,omitempty"`
	Context     int                      `json:"context"`
	ContextSize int                      `json:"contextSize"`
	Tokens      int                      `json:"tokens"`
	Waits       bool                     `json:"waits,omitempty"` // for something that can go to the background
	Background  []claude.Task            `json:"background,omitempty"`
	Agents      []claude.Agent           `json:"agents,omitempty"`
	Todos       map[string][]claude.Todo `json:"todos,omitempty"` // "": its own, else an agent's
	Shell       bool                     `json:"shell,omitempty"` // a ! command runs
	Stale       bool                     `json:"stale,omitempty"` // it starts again once it is idle
	Vault       string                   `json:"vault,omitempty"` // the ID of the AWS Vault it uses
	Icon        *Icon                    `json:"icon,omitempty"`  // nil: nobody chose one
	Focus       string                   `json:"focus,omitempty"` // the device its notices come on
	Check       bool                     `json:"check,omitempty"` // a to-do list started it, to check a task
	Ended       int                      `json:"ended"`           // turns that ended while the server ran: one more is news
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

	// Or one of these is set, and nothing else:
	List    *ListNews    `json:"-"` // news of a to-do list
	Page    *ListPage    `json:"-"` // or all of it, ready to be shown
	Spaces  *Workspace   `json:"-"` // of the projects
	Notices *Notices     `json:"-"` // all there are now
	Claude  *ClaudeCodes `json:"-"`
	Ask     *MCPCall     `json:"-"` // to the main server: a tool of the Terminus MCP is to be used
}

// Overview is the open sessions, and the accounts' usage limits as far as they are known.
type Overview struct {
	Sessions []*State                  `json:"sessions"`
	Limits   map[string][]claude.Limit `json:"limits,omitempty"`
	Vaults   []VaultState              `json:"vaults,omitempty"`
	Differ   int                       `json:"differ,omitempty"` // items that two computers changed: the user has to choose
}

// Call is what a client asks for. The fields used depend on Do.
type Call struct {
	ID       int64             `json:"id"` // the answer has it
	Do       string            `json:"do"`
	Protocol int               `json:"protocol,omitempty"` // hello
	Auth     *Auth             `json:"auth,omitempty"`     // hello, from another device
	To       []string          `json:"to,omitempty"`       // hello: the computer to be connected to, by the way there (computers.go)
	Key      string            `json:"key,omitempty"`      // the session
	From     string            `json:"from,omitempty"`     // the device the user is at: Session.usedBy
	Epoch    int64             `json:"epoch,omitempty"`    // watch: what the client has
	Seq      int64             `json:"seq,omitempty"`
	Past     int64             `json:"past,omitempty"`  // history: Note.Past, or that of the part after it; phone-app-part: from where
	Light    bool              `json:"light,omitempty"` // watch, history: the rows without what is long (lite.go)
	Row      int               `json:"row,omitempty"`   // row: its N; or its place in what history gave for Past
	Open     *Open             `json:"open,omitempty"`
	Prompt   *Prompt           `json:"prompt,omitempty"`
	Media    []string          `json:"media,omitempty"` // the types of the prompt's images
	Request  string            `json:"request,omitempty"`
	Setup    *Setup            `json:"setup,omitempty"` // start, reload: nil to keep it
	Always   bool              `json:"always,omitempty"`
	Text     string            `json:"text,omitempty"` // a reason, title, mode, model, task, command…
	Answers  map[string]string `json:"answers,omitempty"`
	Fields   map[string]any    `json:"fields,omitempty"` // of a query, whose name is in Text
	Keys     *Keys             `json:"keys,omitempty"`   // keys: those of who asks, which are kept if they are newer
	Vault    *VaultCall        `json:"vault,omitempty"`
	Vaults   *SharedVaults     `json:"vaults,omitempty"` // main-vaults: the main server's
	Icon     *Icon             `json:"icon,omitempty"`
	For      *ListFor          `json:"for,omitempty"`    // list: which one, from the app here; else its ID is in Key
	Action   *todo.Action      `json:"action,omitempty"` // list-do
	MCP      *MCPCall          `json:"mcp,omitempty"`
	Told     *MCPTold          `json:"told,omitempty"` // mcp-told: what came of a Reply.Ask
	Move     *Move             `json:"move,omitempty"`
	Share    *ShareCall        `json:"share,omitempty"`
	Shared   *SharedCall       `json:"shared,omitempty"`
	Moving   *Moving           `json:"moving,omitempty"`   // move-begin, move-in, move-out
	Part     *Part             `json:"part,omitempty"`     // move-read, move-write
	Space    *project.Space    `json:"space,omitempty"`    // space-put
	Defaults *project.Defaults `json:"defaults,omitempty"` // space-defaults
	Pid      int               `json:"pid,omitempty"`      // end: of one of the running sessions, whose ID is in Text
	Work     bool              `json:"work,omitempty"`     // add-computer, join-allow, computer-kind: Remote.Work; list-main: for the other one
	Trust    bool              `json:"trust,omitempty"`    // computer-kind
	Use      *Use              `json:"use,omitempty"`      // instead of Work and Trust
	Code     string            `json:"code,omitempty"`     // join-allow, join-done: that the other computer shows; claude-token, main-login: a token
	Join     *joinLine         `json:"join,omitempty"`     // join, from another server
	Now      bool              `json:"now,omitempty"`      // reload: also if that stops something; retire: also if apps show sessions; end: by force; present: the user is there, and looks at the session in Text; find-main: also if the user need not be asked; own-main, join-allow: yes
}

// Open says which session to open: one there is, or a new one.
type Open struct {
	ID     string `json:"id"`
	Resume bool   `json:"resume,omitempty"`
	// A new session can go on from another one, after the message At or else its end.
	Fork       string `json:"fork,omitempty"`
	At         string `json:"at,omitempty"`
	Title      string `json:"title,omitempty"`
	Color      string `json:"color,omitempty"`
	Mode       string `json:"mode,omitempty"`
	NoThinking bool   `json:"noThinking,omitempty"`
	List       string `json:"list,omitempty"` // from another device: the main server's list whose tools it gets
	Icon       *Icon  `json:"icon,omitempty"` // if the server knows none
	Setup

	forTask bool // see State.Check
}

// Setup is what claude is started with. A change (the call "reload") starts it again.
type Setup struct {
	Cwd     string   `json:"cwd"`
	Account string   `json:"account,omitempty"`
	Model   string   `json:"model,omitempty"`
	Effort  string   `json:"effort,omitempty"`
	Dirs    []string `json:"dirs,omitempty"`  // Claude can use these too
	Allow   []string `json:"allow,omitempty"` // tools it may use without asking
	Env     []string `json:"env,omitempty"`
	Vault   string   `json:"vault,omitempty"` // the aws-vault command that gives it access to AWS
	MCP     string   `json:"mcp,omitempty"`   // an --mcp-config

	part bool // from another device: Allow, Env, Vault and MCP stay as they are
}

// Earlier is a session of this computer, open or not.
type Earlier struct {
	ID    string    `json:"id"`
	Cwd   string    `json:"cwd"`
	Title string    `json:"title"`
	Color string    `json:"color,omitempty"`
	Time  time.Time `json:"time"`
}

// Computer is the one the server runs on: what a client elsewhere needs to start a session there.
type Computer struct {
	Name     string   `json:"name"`
	Home     string   `json:"home"`
	Accounts []string `json:"accounts,omitempty"` // besides the main one, which is ""
}

// Known is another computer whose sessions can be used through this server.
type Known struct {
	ID   string   `json:"id"` // its certificate's fingerprint
	Name string   `json:"name"`
	Way  []string `json:"way"`           // Call.To for it: its own ID last
	Via  string   `json:"via,omitempty"` // the name of the computer it is behind
	Use           // not of one that is behind another
}

// Point is a prompt to go back to: a new session with Fork and At does.
type Point struct {
	ID     string    `json:"id"`
	Before string    `json:"before"`
	Text   string    `json:"text"`
	Time   time.Time `json:"time"`
}

// Reply is a line from the server: the answer to a call, or news without an ID: an update of a
// watched session, or all the open sessions, after "follow".
type Reply struct {
	ID        int64              `json:"id,omitempty"`
	Error     string             `json:"error,omitempty"`
	Protocol  int                `json:"protocol,omitempty"`
	Build     string             `json:"build,omitempty"`    // hello: the server's program
	Code      string             `json:"code,omitempty"`     // hello: what it is made of (Client.SameCode)
	Vaults    bool               `json:"vaults,omitempty"`   // hello: it has AWS Vault for its sessions
	Icons     bool               `json:"icons,omitempty"`    // hello: it chooses and keeps their icons
	Keeps     bool               `json:"keeps,omitempty"`    // hello: it keeps the to-do lists
	Moves     bool               `json:"moves,omitempty"`    // hello: sessions can be moved from and to it
	Projects  bool               `json:"projects,omitempty"` // hello: it keeps the projects
	Groups    bool               `json:"groups,omitempty"`   // hello: with the groups of their tabs
	Spaces    *Workspace         `json:"spaces,omitempty"`   // news, after "spaces"; space-put: the one that was put
	Notes     bool               `json:"notes,omitempty"`    // hello: it has notices
	Notices   *Notices           `json:"notices,omitempty"`  // news, after "notices"
	Told      []Notice           `json:"told,omitempty"`     // notice-history
	Updates   bool               `json:"updates,omitempty"`  // hello: it updates Claude Code
	Claude    *ClaudeCodes       `json:"claude,omitempty"`   // news, after "claude"
	Hops      int                `json:"hops,omitempty"`     // hello: how many servers passed it on
	Paired    *Paired            `json:"paired,omitempty"`   // hello: with a pairing code
	Network   *Network           `json:"network,omitempty"`
	Link      string             `json:"link,omitempty"` // to pair with
	Found     []Found            `json:"found,omitempty"`
	Joins     []Join             `json:"joins,omitempty"`
	Tokens    []Token            `json:"tokens,omitempty"`
	Join      *joinLine          `json:"join,omitempty"` // to a server that joins
	Key       string             `json:"key,omitempty"`  // open: names the session from now on
	Overview  *Overview          `json:"overview,omitempty"`
	Earlier   []Earlier          `json:"earlier,omitempty"`
	Points    []Point            `json:"points,omitempty"`
	Past      *Past              `json:"past,omitempty"` // history, which has Past in the call
	Computer  *Computer          `json:"computer,omitempty"`
	Keys      *Keys              `json:"keys,omitempty"`
	Computers []Known            `json:"computers,omitempty"`
	Running   []*running.Session `json:"running,omitempty"` // every session on the computer, of any app
	Stays     bool               `json:"stays,omitempty"`   // end: it was told to, and runs on
	Result    json.RawMessage    `json:"result,omitempty"`  // of a query
	Update    json.RawMessage    `json:"update,omitempty"`
	List      *ListNews          `json:"list,omitempty"` // news, after "list"
	Lists     []ListInfo         `json:"lists,omitempty"`
	Page      *ListPage          `json:"page,omitempty"` // news, after "list-page"
	Work      *ListWork          `json:"work,omitempty"` // list-work
	Sharing   []Sharing          `json:"sharing,omitempty"`
	Preview   *SharePreview      `json:"preview,omitempty"` // share
	Shared    *SharedReply       `json:"shared,omitempty"`
	Ask       *MCPCall           `json:"ask,omitempty"`  // news, after "list-main"
	Text      string             `json:"text,omitempty"` // mcp, claude-update, claude-renew
	Folder    *Folder            `json:"folder,omitempty"`
	Moving    *Moving            `json:"moving,omitempty"`  // move-files
	Part      *Part              `json:"part,omitempty"`    // move-read, phone-app-part
	Tree      *Tree              `json:"tree,omitempty"`    // tree, tree-new (none: the folder can have no worktree), tree-end
	App       *PhoneApp          `json:"app,omitempty"`     // phone-app
	History   []todo.Change      `json:"history,omitempty"` // of a task
}
