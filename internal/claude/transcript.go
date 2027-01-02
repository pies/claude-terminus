package claude

import (
	"bytes"
	"cmp"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	historyBytes = 4 << 20 // the end of the transcript shown when a conversation opens
	historyItems = 360
	earlierBytes = 1 << 20 // read at once of what is before it, or more until there is something to show
	earlierItems = 120
)

// Item is a row of the conversation so far. One of its fields is set.
type Item struct {
	User  *UserItem
	Text  string
	Time  string // of a text, as 15:04
	Tool  *Activity
	Shell *ShellItem
}

type UserItem struct {
	Text   string
	Images []string
	Side   *Side // a side session starts with it
}

// ShellItem is a ! command and what it showed.
type ShellItem struct{ Command, Out, Err string }

// History is the end of a conversation, from its transcript.
type History struct {
	Items       []Item
	Cut         bool  // there is more before it
	Past        int64 // Cut: where in the transcript it starts, for ReadEarlier; 0 if that isn't known
	Title       string
	Color       string
	Model       string
	Used        int  // context in use
	Tokens      int  // used by the model calls read
	Interrupted bool // the user stopped the last turn
}

// Point is a prompt to go back to. Before is the message of Claude's that came before it.
type Point struct {
	ID, Before, Text string
	Time             time.Time
}

// Points are the prompts since the conversation was last compacted.
func Points(id string) (out []Point) {
	f, err := os.Open(FindTranscript(id))
	if err != nil {
		return nil
	}
	defer f.Close()
	before := ""
	lines(f, func(line []byte) {
		var r record
		if !bytes.Contains(line, []byte(`"user"`)) && !bytes.Contains(line, []byte(`"assistant"`)) ||
			decode(line, &r) != nil || r.Message == nil || r.IsSidechain {
			return
		}
		switch {
		case r.IsCompact:
			out, before = nil, ""
		case r.Type == "assistant":
			before = r.UUID
		case r.Type == "user" && !r.IsMeta:
			c := r.Message.Content
			if _, shell := parseShell(c.Text("\n")); shell {
				return
			}
			var texts []string
			for _, b := range c.Blocks {
				if t := promptText(b.Text); b.Type == "text" && t != "" {
					texts = append(texts, t)
				}
			}
			if len(texts) > 0 {
				out = append(out, Point{r.UUID, before, strings.Join(texts, "\n"), r.Timestamp})
			}
		}
	})
	return out
}

// ReadHistory reads the conversation so far, or until the message at; an empty one if there
// is none.
func ReadHistory(id, at string) *History {
	path := FindTranscript(id)
	if path == "" {
		return &History{}
	}
	h := readHistory(path, at, false)
	if info, err := ReadInfo(path); err == nil {
		h.Title, h.Color = info.Title, info.Color
	}
	return h
}

// ReadAgent is what an agent of a session did: its transcript (AgentTranscript).
func ReadAgent(path string) *History { return readHistory(path, "", true) }

// AgentTranscript is the file of a session's agent: by its ID, or by the Agent call that
// started it; "" until Claude Code writes it.
func AgentTranscript(session, agent, toolUse string) string {
	path := FindTranscript(session)
	if path == "" {
		return ""
	}
	dir := filepath.Join(strings.TrimSuffix(path, ".jsonl"), "subagents")
	if agent != "" {
		if f := filepath.Join(dir, "agent-"+agent+".jsonl"); fileExists(f) {
			return f
		}
	}
	if toolUse == "" {
		return ""
	}
	metas, _ := filepath.Glob(filepath.Join(dir, "agent-*.meta.json"))
	for _, m := range metas {
		var meta struct {
			ToolUseID string `json:"toolUseId"`
		}
		if ReadJSON(m, &meta) && meta.ToolUseID == toolUse {
			return strings.TrimSuffix(m, ".meta.json") + ".jsonl"
		}
	}
	return ""
}

// readHistory reads a transcript; sidechain: an agent's, all of whose lines are on one.
func readHistory(path, at string, sidechain bool) *History {
	h := &History{}
	f, err := os.Open(path)
	if err != nil {
		return h
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return h
	}
	size, n := st.Size(), int64(historyBytes)
	data, cut := readTail(f, size, n)
	rows, found := readRecords(data, size-int64(len(data)), at, sidechain)
	for ; at != "" && !found && cut; n *= 4 { // it is further back
		data, cut = readTail(f, size, n*4)
		rows, found = readRecords(data, size-int64(len(data)), at, sidechain)
	}
	tokens := map[string]int{}
	for _, r := range rows {
		if u := r.Message.Usage; u != nil && r.Message.Model != "<synthetic>" && u.Context() > 0 {
			tokens[r.Message.ID] = max(tokens[r.Message.ID], u.Total())
			h.Model, h.Used = r.Message.Model, u.Context()
		}
	}
	if at != "" && !found {
		h.Cut = true
		return h
	}
	for _, n := range tokens {
		h.Tokens += n
	}
	if len(rows) > historyItems {
		rows, cut = rows[len(rows)-historyItems:], true
	}
	if h.Cut = cut; cut {
		h.Past = size - int64(len(data))
		if len(rows) > 0 {
			h.Past = rows[0].pos
		}
	}
	h.show(rows)
	return h
}

// readRecords gives the messages in a part of a transcript that starts at pos, up to the one with
// the ID at, if any.
func readRecords(data []byte, pos int64, at string, sidechain bool) (rows []record, found bool) {
	for line := range bytes.SplitSeq(data, []byte("\n")) {
		start := pos
		pos += int64(len(line)) + 1
		if !bytes.Contains(line, []byte(`"user"`)) && !bytes.Contains(line, []byte(`"assistant"`)) {
			continue
		}
		var r record
		if decode(line, &r) != nil || r.Message == nil || r.IsMeta || r.IsCompact || r.IsSidechain != sidechain ||
			r.Type != "user" && r.Type != "assistant" {
			continue
		}
		r.pos = start
		rows = append(rows, r)
		if at != "" && r.UUID == at {
			return rows, true
		}
	}
	return rows, false
}

// ReadEarlier is a part of a session's conversation that ends where before is in its transcript:
// the History.Past of what comes after it.
func ReadEarlier(id string, before int64) *History {
	h := &History{}
	f, err := os.Open(FindTranscript(id))
	if err != nil {
		return h
	}
	defer f.Close()
	var rows []record
	start, first := before, before
	for n := int64(earlierBytes); start > 0 && len(rows) < earlierItems/4; n *= 4 {
		var data []byte
		data, _ = readTail(f, before, n)
		start, first = max(0, before-n), before-int64(len(data))
		rows, _ = readRecords(data, first, "", false)
	}
	if h.Cut = start > 0; h.Cut {
		h.Past = first
	}
	if len(rows) > earlierItems {
		rows, h.Cut = rows[len(rows)-earlierItems:], true
	}
	if h.Cut && len(rows) > 0 {
		h.Past = rows[0].pos
	}
	h.show(rows)
	// The results of its last tools can be in what comes after.
	open := map[string]*Activity{}
	for _, it := range h.Items {
		if it.Tool != nil && !it.Tool.Done {
			open[it.Tool.ID] = it.Tool
		}
	}
	if len(open) > 0 {
		data := make([]byte, earlierBytes)
		n, _ := f.ReadAt(data, before)
		after, _ := readRecords(data[:n], before, "", false)
		for _, r := range after {
			finishTools(open, r)
		}
		for _, a := range open {
			a.Done = true // it doesn't run any more, whatever became of it
		}
	}
	return h
}

func finishTools(tools map[string]*Activity, r record) {
	for _, b := range r.Message.Content.Blocks {
		if b.Type == "tool_result" {
			if a := tools[b.ToolUseID]; a != nil {
				a.finish(b, r.ToolUseResult)
			}
		}
	}
}

// show makes the rows of the conversation from its messages.
func (h *History) show(rows []record) {
	tools := map[string]*Activity{}
	var shell *ShellItem
	text := "" // of the message being read: a transcript has a line for each of its blocks
	for _, r := range rows {
		c := r.Message.Content
		h.Interrupted = r.Type == "user" && strings.HasPrefix(c.Text("\n"), interrupted)
		if r.Type == "assistant" {
			for _, b := range c.Blocks {
				switch b.Type {
				case "text":
					if strings.TrimSpace(b.Text) == "" {
						continue
					}
					if n := len(h.Items); text == r.Message.ID && n > 0 && h.Items[n-1].Text != "" {
						h.Items[n-1].Text += "\n\n" + b.Text
					} else {
						h.Items = append(h.Items, Item{Text: b.Text, Time: clock(r.Timestamp)})
					}
					text = r.Message.ID
				case "tool_use":
					a := newActivity(b, r.Timestamp)
					tools[b.ID] = a
					h.Items = append(h.Items, Item{Tool: a})
				}
			}
			continue
		}
		finishTools(tools, r)
		if sh, ok := parseShell(c.Text("\n")); ok {
			if sh.Command != "" {
				shell = &sh
				h.Items = append(h.Items, Item{Shell: shell})
			} else if shell != nil { // the output may be a message of its own
				shell.Out, shell.Err = sh.Out, sh.Err
			}
			continue
		}
		var texts []string
		var side *Side
		for _, b := range c.Blocks {
			if b.Type == "text" {
				if s, _ := splitSide(b.Text); s != nil {
					side = s
				}
				if t := promptText(b.Text); t != "" {
					texts = append(texts, t)
				}
			}
		}
		if images := c.Images(); len(texts) > 0 || len(images) > 0 {
			h.Items = append(h.Items, Item{User: &UserItem{strings.Join(texts, "\n"), images, side}})
		}
	}
}

// Colors are the prompt colors Claude Code knows (/color).
var Colors = []string{"red", "blue", "green", "yellow", "purple", "orange", "pink", "cyan"}

// Resume fills in what is known of a session from its history.
func (s *Session) Resume(h *History) {
	if h.Title != "" {
		s.Title = h.Title
	}
	if s.Color == "" || s.Color == "default" || slices.Contains(Colors, s.Color) { // the others only the app keeps
		s.Color = cmp.Or(h.Color, s.Color)
	}
	s.Model, s.ContextUsed, s.oldTokens = h.Model, h.Used, h.Tokens
	s.Interrupted = h.Interrupted
}

var (
	commandName = regexp.MustCompile(`<command-name>(/[^<]+)</command-name>`)
	commandArgs = regexp.MustCompile(`(?s)<command-args>(.*?)</command-args>`)
	bashInput   = regexp.MustCompile(`(?s)<bash-input>(.*?)</bash-input>`)
	bashOut     = regexp.MustCompile(`(?s)<bash-stdout>(.*?)</bash-stdout>`)
	bashErr     = regexp.MustCompile(`(?s)<bash-stderr>(.*?)</bash-stderr>`)
)

func group(re *regexp.Regexp, s string) string {
	if m := re.FindStringSubmatch(s); m != nil {
		return m[1]
	}
	return ""
}

func parseShell(text string) (ShellItem, bool) {
	if !strings.HasPrefix(strings.TrimSpace(text), "<bash-") {
		return ShellItem{}, false
	}
	return ShellItem{strings.TrimSpace(group(bashInput, text)), strings.TrimRight(group(bashOut, text), " \n"),
		strings.TrimRight(group(bashErr, text), " \n")}, true
}

// promptText is a prompt as typed: without command wrappers and the system's notes.
const interrupted = "[Request interrupted" // what Claude Code writes when the user stops a turn

func promptText(text string) string {
	_, text = splitSide(text)
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, "<command-") {
		if name := group(commandName, text); name != "" {
			return strings.TrimSpace(name + " " + strings.TrimSpace(group(commandArgs, text)))
		}
	}
	if strings.HasPrefix(text, "<") || strings.HasPrefix(text, interrupted) {
		return ""
	}
	return text
}

// --- the files a session changed ------------------------------------------------------

type Edit struct {
	Time, Tool string
	Hunks      []Hunk
}

type FileChange struct {
	Path           string
	Edits          []Edit
	Added, Removed int
	Created        bool
}

// Changes follows a transcript for the files its session changed. It is not safe for use
// from several goroutines at once.
type Changes struct {
	Path  string
	Files map[string]*FileChange
	pos   int64
	calls map[string][2]string // tool call -> its name and time
}

func NewChanges(path string) *Changes {
	return &Changes{Path: path, Files: map[string]*FileChange{}, calls: map[string][2]string{}}
}

// Read takes in what was written since the last time, and says whether a file changed.
func (c *Changes) Read() bool {
	f, err := os.Open(c.Path)
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() == c.pos {
		return false
	}
	if st.Size() < c.pos { // written anew
		*c = *NewChanges(c.Path)
	}
	data, err := io.ReadAll(io.NewSectionReader(f, c.pos, st.Size()-c.pos))
	if err != nil {
		return false
	}
	end := bytes.LastIndexByte(data, '\n') + 1
	c.pos += int64(end)
	changed := false
	for line := range bytes.SplitSeq(data[:end], []byte("\n")) {
		// Only lines that can hold a tool call or a diff are decoded.
		if !bytes.Contains(line, []byte(`"tool_use"`)) && !bytes.Contains(line, []byte(`"structuredPatch"`)) &&
			!bytes.Contains(line, []byte(`"bashEditDiff"`)) {
			continue
		}
		var r record
		if decode(line, &r) != nil || r.Message == nil {
			continue
		}
		for _, b := range r.Message.Content.Blocks {
			switch b.Type {
			case "tool_use":
				c.calls[b.ID] = [2]string{b.Name, r.Timestamp.Local().Format("15:04")}
			case "tool_result":
				if b.IsError {
					continue
				}
				for _, ch := range changesIn(r.ToolUseResult) {
					fc := c.Files[ch.Path]
					if fc == nil {
						fc = &FileChange{Path: ch.Path, Created: ch.Created}
						c.Files[ch.Path] = fc
					}
					call := c.calls[b.ToolUseID]
					fc.Edits = append(fc.Edits, Edit{call[1], call[0], ch.Hunks})
					add, rem := Count(ch.Hunks)
					fc.Added, fc.Removed = fc.Added+add, fc.Removed+rem
					changed = true
				}
			}
		}
	}
	return changed
}

// List is the changed files, by path.
func (c *Changes) List() []*FileChange {
	var out []*FileChange
	for _, f := range c.Files {
		out = append(out, f)
	}
	slices.SortFunc(out, func(a, b *FileChange) int { return strings.Compare(a.Path, b.Path) })
	return out
}

// Said is something said in a conversation.
type Said struct {
	User bool
	Text string
}

const talkBytes = 1_500_000

// Talk is what was said in a transcript from an offset on (at most its last part), and where
// it ends now.
func Talk(path string, from int64) (said []Said, end int64, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, 0, err
	}
	if from > st.Size() {
		from = 0
	}
	from = max(from, st.Size()-talkBytes)
	data, err := io.ReadAll(io.NewSectionReader(f, from, st.Size()-from))
	if err != nil {
		return nil, 0, err
	}
	data = data[:bytes.LastIndexByte(data, '\n')+1] // a line being written is read the next time
	for line := range bytes.SplitSeq(data, []byte("\n")) {
		if !bytes.Contains(line, []byte(`"user"`)) && !bytes.Contains(line, []byte(`"assistant"`)) {
			continue
		}
		var r record
		if decode(line, &r) != nil || r.Message == nil || r.IsMeta || r.IsCompact || r.IsSidechain ||
			r.Type != "user" && r.Type != "assistant" {
			continue
		}
		var texts []string
		for _, b := range r.Message.Content.Blocks {
			if b.Type == "text" {
				if t := promptText(systemNote.ReplaceAllString(b.Text, "")); t != "" {
					texts = append(texts, t)
				}
			}
		}
		if len(texts) > 0 {
			said = append(said, Said{r.Type == "user", strings.Join(texts, "\n")})
		}
	}
	return said, from + int64(len(data)), nil
}

var systemNote = regexp.MustCompile(`(?s)<system-reminder>.*?</system-reminder>|<pasted_content.*?</pasted_content[^>]*>`)
