package todo

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// The Terminus MCP: "terminus mcp", a server the app starts with each of its Claude
// sessions (see MCPConfig), over stdio. Its tools read and change the To Do list of the
// session's project, and know the task the session was started for.

// What the app tells the server about its session, in its environment.
const (
	EnvList    = "CLAUDE_TERMINUS_LIST"      // the list's Target, when the app knows it
	EnvProject = "CLAUDE_TERMINUS_PROJECT"   // the window's project, else the folder decides
	EnvSession = "CLAUDE_TERMINUS_SESSION"   // the session's ID: its task is linked to it
	envServer  = "CLAUDE_TERMINUS_SERVER"    // a server's socket: the list is there, not in a file here
	envNewer   = "CLAUDE_TERMINUS_MCP_NEWER" // set when the server started again on a newer program
)

// MCPConfig is the --mcp-config of a session: this program as the "terminus" server.
func MCPConfig(exe, list, project, session string) string {
	env := map[string]string{EnvSession: session}
	if list != "" {
		env[EnvList] = list
	}
	if project != "" {
		env[EnvProject] = project
	}
	data, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{
		"terminus": map[string]any{"type": "stdio", "command": exe, "args": []string{"mcp"}, "env": env},
	}})
	return string(data)
}

// MCPThrough is MCPConfig for a session whose tools go through a server; list is an ID of the server's.
func MCPThrough(exe, socket, list, session string) string {
	data, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{
		"terminus": map[string]any{"type": "stdio", "command": exe, "args": []string{"mcp"},
			"env": map[string]string{EnvSession: session, EnvList: list, envServer: socket}},
	}})
	return string(data)
}

// Through asks a server for what a tool gives; no tool: the MCP's instructions.
type Through func(socket, list, session, tool string, args map[string]string) (string, error)

// CallTool is what a server does for another computer's session. target "": the app's list.
func CallTool(target, session, from, tool string, args map[string]string) (string, error) {
	s := &mcpServer{list: target, session: session, from: from}
	if tool == "" {
		return s.instructions(), nil
	}
	return s.call(tool, args)
}

type mcpServer struct {
	socket                      string // "": the list is here
	through                     Through
	list, project, session, cwd string
	from                        string // the computer that calls, if its text is not to be trusted (foreign.go)
}

// MCP serves the Terminus MCP on in and out until in ends. through is used when the list is on
// another computer.
func MCP(in io.Reader, out io.Writer, cwd string, through Through) error {
	s := &mcpServer{os.Getenv(envServer), through, os.Getenv(EnvList), os.Getenv(EnvProject), os.Getenv(EnvSession), cwd, ""}
	// The list shows which sessions have their server running.
	if l, err := s.open(); err == nil {
		l.s.serverStarted(os.Getpid(), s.session)
		l.close()
		defer func() {
			if l, err := s.open(); err == nil {
				l.s.serverEnded(os.Getpid())
				l.close()
			}
		}()
	}
	r := bufio.NewReader(in)
	enc := json.NewEncoder(out)
	// A session keeps its server for as long as it runs. When the app is updated, the
	// server starts again on the new program (same pipes, same process) and tells Claude
	// that its tools changed, so that the session gets the new ones.
	exe, _ := os.Executable()
	built := modTime(exe)
	if os.Getenv(envNewer) != "" {
		os.Unsetenv(envNewer)
		enc.Encode(map[string]any{"jsonrpc": "2.0", "method": "notifications/tools/list_changed"})
	}
	for {
		line, err := r.ReadBytes('\n')
		if len(strings.TrimSpace(string(line))) > 0 {
			var req struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
				Params json.RawMessage `json:"params"`
			}
			if json.Unmarshal(line, &req) != nil {
				enc.Encode(map[string]any{"jsonrpc": "2.0", "id": nil, "error": map[string]any{"code": -32700, "message": "parse error"}})
			} else if len(req.ID) > 0 && string(req.ID) != "null" { // notifications get no answer
				result, rpcErr := s.handle(req.Method, req.Params)
				reply := map[string]any{"jsonrpc": "2.0", "id": req.ID}
				if rpcErr != nil {
					reply["error"] = rpcErr
				} else {
					reply["result"] = result
				}
				if err := enc.Encode(reply); err != nil {
					return err
				}
			}
			if now := modTime(exe); r.Buffered() == 0 && !built.IsZero() && now.After(built) {
				// Only when nothing waits in the buffer: the new program can't see it.
				syscall.Exec(exe, os.Args, append(os.Environ(), envNewer+"=1"))
				built = now // it failed: go on as this one
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
	}
}

func (s *mcpServer) handle(method string, params json.RawMessage) (any, map[string]any) {
	switch method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		json.Unmarshal(params, &p)
		if p.ProtocolVersion == "" {
			p.ProtocolVersion = "2025-06-18"
		}
		return map[string]any{
			"protocolVersion": p.ProtocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": true}},
			"serverInfo":      map[string]any{"name": "terminus", "version": "1"},
			"instructions":    s.instructions(),
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		if strings.Contains(s.cwd, "/.claude/worktrees/") {
			return map[string]any{"tools": append(slices.Clone(mcpTools), mergeTool)}, nil
		}
		return map[string]any{"tools": mcpTools}, nil
	case "tools/call":
		var p struct {
			Name      string            `json:"name"`
			Arguments map[string]string `json:"arguments"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, map[string]any{"code": -32602, "message": err.Error()}
		}
		text, err := s.call(p.Name, p.Arguments)
		if err != nil {
			text = err.Error()
		}
		return map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}, "isError": err != nil}, nil
	}
	return nil, map[string]any{"code": -32601, "message": "no method " + method}
}

// modTime is when the file at path was last written; zero when it can't tell.
func modTime(path string) time.Time {
	if fi, err := os.Stat(path); err == nil {
		return fi.ModTime()
	}
	return time.Time{}
}

const (
	fromArg     = "who the task is from: the person who asked for it, by name (\"Marek\"), when it came from someone"
	viaArg      = "how it came: \"Slack\", \"email\", \"Jira\", \"a meeting\", \"a call\""
	linkArg     = "a link to where it came from, when there is one: the Slack message, the email, the Jira comment"
	priorityArg = "its priority, P1 (the most urgent) to P5, when the user gave one or it is clear (an outage, a deadline today); else leave it out"
)

const kindArg = "what kind of task it is, if it isn't plain work to do: \"reply\" (someone waits for the user's answer), \"waiting\" (for a person, a release, a date), \"later\" (an idea), \"judge\" (it needs the user's opinion), or \"test\" (only the user can test it, as in their car)"

const itemFormat = `An item's text is "title | details": the title says what is to be done in at most 6 words, starting with a capital letter; the details give the status and the next step in one or two short sentences. Jira keys and merge request links go at the very end, after " - ".`

var mcpTools = []map[string]any{
	tool("todo_list", "The user's To Do list of this project, as kept in the Terminus app: themes, with their tasks indented under them, some in groups (a line that ends with \":\"); \"+\" marks a done item. Each line ends with the item's ID (\" ^k3f9\"), after who it is from and how, if known (\"(from Marek via Slack)\"), and its priority, if it has one (\"[P2]\", P1 the most urgent). A tag before that says what kind of task it is, if not plain work: #reply, #judge, #test, #waiting, #later.", nil, nil),
	tool("todo_add", "Adds a task to the user's To Do list, under a theme. Not for a next step of a task that is there (put it in that task's details), and not for testing what you built: test it yourself. Add one to judge only when it needs the user's opinion (how a new UI feels, whether a computed order makes sense), and one to test only when no test, script or device you can reach could do it (Android Auto in their car). When someone asked for it, say who (from), how (via) and where (link), not in the text. "+itemFormat, map[string]string{
		"text":     "the task: \"title | details\"",
		"theme":    "the theme or group it goes under, by its name (as todo_list shows it; \"Theme: Group\" when two groups have the same name); else it goes on top, and the app's next update finds it a theme",
		"parent":   "for a subtask (a step of a bigger task): the ID of the task it goes under, in place of theme",
		"from":     fromArg,
		"via":      viaArg,
		"link":     linkArg,
		"priority": priorityArg,
		"kind":     kindArg,
	}, []string{"text"}),
	tool("todo_update", "Changes an item of the To Do list: new details (the title stays), or a whole new text, or who it is from and how it came. When the task now waits for something (a date, a deploy, a run), also call todo_wait: the details alone don't make the app watch for it. "+itemFormat, map[string]string{
		"id":       "the item's ID; without one, the task this session was started for",
		"details":  "the new details: status and next step",
		"text":     "the whole new text, \"title | details\", in place of details",
		"from":     fromArg + "; \"\" takes it away",
		"via":      viaArg + "; \"\" takes it away",
		"link":     linkArg + "; \"\" takes it away",
		"priority": priorityArg + "; \"\" takes it away",
		"kind":     kindArg + "; \"todo\" makes it plain work again",
	}, nil),
	tool("todo_wait", "Makes a task wait for an event: a time (until), or something that happens elsewhere (for), like a deploy (\"odyssey-go 1.10.0 on production\") or a merge; or both, to check from that time on; or another task to be done first (after), or a reply to an email (email); alone or together. The app tells the user when it happens: a time when it comes, a task when it is ticked, the rest by a check every half hour. None of them: the task waits for nothing.", map[string]string{
		"id":    "the task's ID; without one, the task this session was started for",
		"until": "a local time: \"2026-12-16 09:00\", or a day: \"2026-12-16\"",
		"for":   "what to wait for, so that a check can tell: the app or thing, the version or state, and where",
		"after": "the ID of another task (^k3f9) that has to be done first: the app tells the user when it is ticked",
		"email": "an email a reply to which it waits for: its subject, who it went to and when it was sent, or a link to it; a check every half hour looks in the user's mail",
	}, nil),
	tool("todo_get", "One item of the To Do list, all there is about it: its text and ID, its theme, its subitems, who it is from, what it waits for, and its history (what happened to it, when and by whom).", map[string]string{
		"id": "the item's ID; without one, the task this session was started for",
	}, nil),
	tool("todo_done", "Ticks an item of the To Do list as done, once the work is finished (merged and released where that is the user's way).", map[string]string{
		"id": "the item's ID; without one, the task this session was started for",
	}, nil),
}

// mergeTool is for a child session, in its own worktree. The server does it (worktree.go there).
var mergeTool = tool("ask_to_merge", "Asks the main session to merge this child session's branch, when the work here is finished, tested and committed. The main session gets it as a message as soon as it is free.", map[string]string{
	"summary": "what was done here and why, what was tested, and what to look out for in the merge: a few sentences. The commits' titles go with it anyway",
}, []string{"summary"})

func tool(name, about string, args map[string]string, required []string) map[string]any {
	props := map[string]any{}
	for k, v := range args {
		props[k] = map[string]any{"type": "string", "description": v}
	}
	schema := map[string]any{"type": "object", "properties": props}
	if required != nil {
		schema["required"] = required
	}
	return map[string]any{"name": name, "description": about, "inputSchema": schema}
}

func (s *mcpServer) open() (*listDB, error) {
	if s.socket != "" {
		return nil, errNoList
	}
	var cfg *Config
	if s.list != "" {
		cfg = listOf(s.list)
	}
	if cfg == nil {
		cfg = listFor(s.project, s.cwd)
	}
	if cfg == nil {
		cfg = listFor("", s.cwd)
	}
	return openList(cfg)
}

// task is the ID of the session's task, if it was started for one.
func (s *mcpServer) task(l *listDB) string {
	if s.session == "" {
		return ""
	}
	return l.s.taskOf(s.session)
}

func (s *mcpServer) instructions() string {
	if s.socket != "" {
		if text, err := s.through(s.socket, s.list, s.session, "", nil); err == nil && text != "" {
			return text
		}
	}
	text := "These tools read and change the user's To Do list in the Terminus app, the one of this project. Use them, not files, for that list."
	l, err := s.open()
	if err != nil {
		return text
	}
	defer l.close()
	if id := s.task(l); id != "" {
		if it := l.item(id); it != nil && len(it.Children) > 0 {
			text += fmt.Sprintf(" This session was started for the theme ^%s, %q, and its tasks. As the work moves on, keep each task's details current with todo_update (with its ID): the status and the next step, in a sentence or two. As soon as a task is finished, tick it with todo_done (with its ID) right away, without being asked.", id, it.Text)
		} else if it != nil {
			text += fmt.Sprintf(" This session was started for its task ^%s, %q. As the work moves on, keep that task's details current with todo_update (no ID needed): the status and the next step, in a sentence or two. As soon as the task is finished, tick it with todo_done (no ID needed) right away, without being asked; if only part of it is done, update its details instead. When it can only go on after something happens (a deploy, a merge, a date), say so with todo_wait.", id, it.Text)
		}
	}
	return text
}

func (s *mcpServer) call(name string, args map[string]string) (string, error) {
	if s.socket != "" || name == "ask_to_merge" {
		return s.through(s.socket, s.list, s.session, name, args)
	}
	l, err := s.open()
	if err != nil {
		return "", err
	}
	defer l.close()
	l.s.who = "session:" + cmp.Or(s.session, "?")
	c := mcpCall{s, l, name}
	id := strings.TrimPrefix(strings.TrimSpace(args["id"]), "^")
	if id == "" && (name == "todo_update" || name == "todo_done" || name == "todo_wait" || name == "todo_get") {
		if id = s.task(l); id == "" {
			return "", errors.New("this session was not started for a task: give the item's ID")
		}
	}
	switch name {
	case "todo_list":
		return c.list()
	case "todo_add":
		return c.add(args)
	case "todo_update":
		return c.update(id, args)
	case "todo_wait":
		return c.wait(id, args)
	case "todo_get":
		c.log(id)
		return l.about(id)
	case "todo_done":
		if err := l.done(id); err != nil {
			return "", err
		}
		c.log(id)
		return "Ticked ^" + id + ".", nil
	}
	return "", errors.New("no tool " + name)
}

// mcpCall is a call of one of the tools, on the list.
type mcpCall struct {
	s    *mcpServer
	l    *listDB
	name string
}

// log keeps that the session called the tool, on an item ("" for none), with its title then.
func (c mcpCall) log(id string) {
	title := ""
	if it := c.l.item(id); it != nil {
		title, _ = Split(it.Text)
	}
	c.l.s.called(c.s.session, c.name, id, title)
}

func (c mcpCall) list() (string, error) {
	c.log("")
	text, err := c.l.text()
	if err != nil {
		return "", err
	}
	kinds := map[string]string{}
	for id, k := range c.l.s.kinds() {
		kinds[id] = k.kind
	}
	text = tagged(text, kinds)
	text = withPriorities(withOrigins(text, c.l.s.origins()), c.l.s.priorities())
	if t := c.s.task(c.l); t != "" {
		text = "(This session's task is ^" + t + ".)\n\n" + text
	}
	if strings.TrimSpace(text) == "" {
		text = "The list is empty."
	}
	return text, nil
}

func (c mcpCall) add(args map[string]string) (string, error) {
	kind, err := ParseKind(args["kind"])
	if err != nil {
		return "", err
	}
	var id string
	found := true
	if args["parent"] != "" {
		id, err = c.l.addSub(args["parent"], args["text"])
	} else {
		id, found, err = c.l.add(args["theme"], args["text"])
	}
	if err != nil {
		return "", err
	}
	if p, err := ParsePriority(args["priority"]); err == nil && p > 0 {
		c.l.s.setPriority(id, p)
	}
	c.l.s.setKind(id, kind)
	c.l.s.setForeign(id, c.s.from)
	if o := (Origin{clean(args["from"]), clean(args["via"]), clean(args["link"])}); o.Label() != "" {
		c.l.s.setOrigin(id, o)
	}
	c.log(id)
	if args["theme"] != "" && !found {
		return "Added on top, as ^" + id + ": the list has no theme " + strconv.Quote(args["theme"]) + " (the app's next update finds it one).", nil
	}
	return "Added, as ^" + id + ".", nil
}

// update gives an item new details or text, and who it is from and its priority, of what args has.
func (c mcpCall) update(id string, args map[string]string) (string, error) {
	who, newWho := args["from"]
	via, newVia := args["via"]
	link, newLink := args["link"]
	prio, newPrio := args["priority"]
	kindText, newKind := args["kind"]
	kind, err := ParseKind(kindText)
	if err != nil {
		return "", err
	}
	c.l.s.setForeign(id, c.s.from) // before there is something to check
	if text := args["text"]; text != "" {
		err = c.l.edit(id, text)
	} else if details, ok := args["details"]; ok {
		err = c.l.note(id, details)
	} else if !newWho && !newVia && !newLink && !newPrio && !newKind {
		return "", errors.New("give details, text, from, via, link, priority or kind")
	} else if c.l.item(id) == nil {
		return "", fmt.Errorf("no item has the ID %s", id)
	}
	if err != nil {
		return "", err
	}
	if newKind {
		if err := c.l.s.setKind(id, kind); err != nil {
			return "", err
		}
	}
	if newPrio {
		p, err := ParsePriority(prio)
		if err != nil {
			return "", err
		}
		if err := c.l.s.setPriority(id, p); err != nil {
			return "", err
		}
	}
	if newWho || newVia || newLink {
		o := c.l.s.origins()[id]
		if newLink {
			o.Link = clean(link)
		}
		if newWho {
			o.Who = clean(who)
		}
		if newVia {
			o.Via = clean(via)
		}
		if err := c.l.s.setOrigin(id, o); err != nil {
			return "", err
		}
	}
	c.log(id)
	return "Changed ^" + id + ".", nil
}

// wait makes an item wait for a time, something to happen, another item, or an email; with
// none of them, for nothing.
func (c mcpCall) wait(id string, args map[string]string) (string, error) {
	var at time.Time
	if until := strings.TrimSpace(args["until"]); until != "" {
		var err error
		if at, err = ParseWhen(until, time.Now()); err != nil {
			return "", err
		}
	}
	if c.l.item(id) == nil {
		return "", fmt.Errorf("no item has the ID %s", id)
	}
	what := strings.Join(strings.Fields(args["for"]), " ")
	after := strings.TrimPrefix(strings.TrimSpace(args["after"]), "^")
	email := clean(args["email"])
	if after != "" {
		if after == id {
			return "", errors.New("a task can't wait for itself")
		}
		if c.l.item(after) == nil {
			return "", fmt.Errorf("no item has the ID %s", after)
		}
	}
	if at.IsZero() && what == "" && after == "" && email == "" {
		c.l.s.clearEvent(id)
		c.log(id)
		return "^" + id + " waits for nothing now.", nil
	}
	c.l.s.setForeign(id, c.s.from)
	if err := c.l.s.setEvent(Event{Item: id, At: at, What: what, After: after, Email: email}); err != nil {
		return "", err
	}
	c.log(id)
	return "^" + id + " waits for " + c.l.s.events()[id].Label() + ".", nil
}

// clean makes one line of what Claude gives.
func clean(s string) string { return strings.Join(strings.Fields(s), " ") }

// withOrigins puts who each task is from before its ID, on the list's lines.
func withOrigins(text string, origins map[string]Origin) string {
	if len(origins) == 0 {
		return text
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		at := strings.LastIndex(line, " ^")
		if at < 0 {
			continue
		}
		if o, ok := origins[strings.TrimSpace(line[at+2:])]; ok && o.Label() != "" {
			label := o.Label()
			if o.Link != "" {
				label += ": " + o.Link
			}
			lines[i] = line[:at] + " (" + label + ")" + line[at:]
		}
	}
	return strings.Join(lines, "\n")
}

// about is all there is about an item, for todo_get.
func (l *listDB) about(id string) (string, error) {
	text, err := l.text()
	if err != nil {
		return "", err
	}
	var it, theme *Item
	for _, t := range Parse(text) {
		if f := findItem([]*Item{t}, id); f != nil {
			it, theme = f, t
		}
	}
	if it == nil {
		return "", fmt.Errorf("no item has the ID %s", id)
	}
	mark := "-"
	if it.Done {
		mark = "+"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s ^%s\n", mark, it.Text, it.ID)
	if theme != it {
		fmt.Fprintf(&b, "Theme: %s ^%s\n", theme.Name(), theme.ID)
	}
	if len(it.Children) > 0 {
		b.WriteString("Subitems:\n")
		var walk func([]*Item, int)
		walk = func(items []*Item, depth int) {
			for _, c := range items {
				m := "-"
				if c.Done {
					m = "+"
				}
				fmt.Fprintf(&b, "%s%s %s ^%s\n", strings.Repeat("  ", depth+1), m, c.Text, c.ID)
				walk(c.Children, depth+1)
			}
		}
		walk(it.Children, 0)
	}
	if p := l.s.priorities()[id]; p > 0 {
		fmt.Fprintf(&b, "Priority: P%d\n", p)
	}
	if o, ok := l.s.origins()[id]; ok {
		fmt.Fprintf(&b, "Where it came from: %s", o.Label())
		if o.Link != "" {
			b.WriteString(" (" + o.Link + ")")
		}
		b.WriteString("\n")
	}
	if e, ok := l.s.events()[id]; ok {
		state := "waiting"
		if !e.Waiting() {
			state = "happened " + e.Happened.Format("2006-01-02 15:04")
		}
		fmt.Fprintf(&b, "Waits for: %s (%s)", e.Label(), state)
		if e.Note != "" {
			b.WriteString("; last check: " + e.Note)
		}
		b.WriteString("\n")
	}
	if h := l.s.history(id); len(h) > 0 {
		b.WriteString("History:\n")
		for _, c := range h[max(0, len(h)-30):] {
			fmt.Fprintf(&b, "- %s, %s: %s\n", c.At.Format("2006-01-02 15:04"), c.Who, c.What)
		}
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

// withPriorities puts each item's priority before its ID, on the list's lines: " [P2] ^k3f9".
func withPriorities(text string, priorities map[string]int) string {
	if len(priorities) == 0 {
		return text
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if at := strings.LastIndex(line, " ^"); at >= 0 {
			if p := priorities[strings.TrimSpace(line[at+2:])]; p > 0 {
				lines[i] = line[:at] + fmt.Sprintf(" [P%d]", p) + line[at:]
			}
		}
	}
	return strings.Join(lines, "\n")
}
