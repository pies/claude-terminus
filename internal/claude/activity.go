package claude

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"time"
)

const maxResult = 60_000 // characters of a tool result kept

// Activity is a tool call with its result.
type Activity struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Input   Args     `json:"input,omitempty"`
	Time    string   `json:"time,omitempty"` // 14:02
	Done    bool     `json:"done,omitempty"`
	Error   bool     `json:"error,omitempty"`
	Text    string   `json:"text,omitempty"`
	Images  []string `json:"images,omitempty"`  // base64
	Changes []Change `json:"changes,omitempty"` // files it changed
}

// Change is what one tool call did to a file.
type Change struct {
	Path    string `json:"path"`
	Hunks   []Hunk `json:"hunks"`
	Created bool   `json:"created,omitempty"`
}

type Hunk struct {
	OldStart int      `json:"oldStart"`
	OldLines int      `json:"oldLines"`
	NewStart int      `json:"newStart"`
	NewLines int      `json:"newLines"`
	Lines    []string `json:"lines"`
}

// Count is the number of added and removed lines.
func Count(hunks []Hunk) (added, removed int) {
	for _, h := range hunks {
		for _, l := range h.Lines {
			if strings.HasPrefix(l, "+") {
				added++
			} else if strings.HasPrefix(l, "-") {
				removed++
			}
		}
	}
	return
}

func newActivity(b Block, at time.Time) *Activity {
	return &Activity{ID: b.ID, Name: b.Name, Input: ParseArgs(b.Input), Time: clock(at)}
}

// clock is the time of day of a message, or nothing if it is not known.
func clock(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return at.Local().Format("15:04")
}

// finish adds the result of the call: its content block, and what Claude Code says of it.
func (a *Activity) finish(b Block, extra json.RawMessage) {
	a.Done, a.Error, a.Images = true, b.IsError, nil
	a.Text = ""
	if b.Content != nil {
		a.Text, a.Images = b.Content.Text("\n"), b.Content.Images()
	}
	if r := []rune(a.Text); len(r) > maxResult {
		a.Text = string(r[:maxResult]) + "\n…"
	}
	if !a.Error {
		a.Changes = changesIn(extra)
	}
}

// changesIn reads the diffs Claude Code puts in a tool's result: structuredPatch of Edit and
// Write (a new file's content as one hunk), bashEditDiff of a shell command.
func changesIn(extra json.RawMessage) []Change {
	if len(extra) == 0 || extra[0] != '{' {
		return nil
	}
	var r struct {
		FilePath string  `json:"filePath"`
		Type     string  `json:"type"`
		Content  string  `json:"content"`
		Patch    *[]Hunk `json:"structuredPatch"`
		Bash     *struct {
			Files []struct {
				FilePath string `json:"filePath"`
				Hunks    []Hunk `json:"hunks"`
			} `json:"files"`
		} `json:"bashEditDiff"`
	}
	if decode(extra, &r) != nil {
		return nil
	}
	var out []Change
	if r.FilePath != "" && r.Patch != nil {
		hunks := *r.Patch
		if len(hunks) == 0 && r.Type == "create" && r.Content != "" {
			lines := strings.Split(r.Content, "\n")
			h := Hunk{NewStart: 1, NewLines: len(lines)}
			for _, l := range lines {
				h.Lines = append(h.Lines, "+"+l)
			}
			hunks = []Hunk{h}
		}
		out = append(out, Change{r.FilePath, hunks, r.Type == "create"})
	}
	if r.Bash != nil {
		for _, f := range r.Bash.Files {
			if f.FilePath != "" {
				out = append(out, Change{f.FilePath, f.Hunks, false})
			}
		}
	}
	return out
}

// ProposedHunks is the diff of an Edit, MultiEdit or Write that asks for permission.
func ProposedHunks(name string, raw json.RawMessage) []Hunk {
	var in struct {
		Old     string `json:"old_string"`
		New     string `json:"new_string"`
		Content string `json:"content"`
		Edits   []struct {
			Old string `json:"old_string"`
			New string `json:"new_string"`
		} `json:"edits"`
	}
	decode(raw, &in)
	hunk := func(old, new string) Hunk {
		var h Hunk
		if old != "" {
			for _, l := range strings.Split(old, "\n") {
				h.Lines = append(h.Lines, "-"+l)
			}
		}
		for _, l := range strings.Split(new, "\n") {
			h.Lines = append(h.Lines, "+"+l)
		}
		return h
	}
	switch name {
	case "Edit":
		return []Hunk{hunk(in.Old, in.New)}
	case "Write":
		return []Hunk{hunk("", in.Content)}
	case "MultiEdit":
		var out []Hunk
		for _, e := range in.Edits {
			out = append(out, hunk(e.Old, e.New))
		}
		return out
	}
	return nil
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	return s
}

// Summary is a few words on what the call is about.
func (a *Activity) Summary(cwd string) string {
	if a.Name == "Bash" {
		return firstLine(a.Input.First("description", "command"))
	}
	if p := a.Input.First("file_path", "notebook_path", "path"); p != "" {
		return Short(p, cwd)
	}
	if s := a.Input.First("pattern", "url", "query", "description", "subject", "skill", "prompt"); s != "" {
		return firstLine(s)
	}
	if list, ok := a.Input["questions"].([]any); ok && len(list) > 0 {
		if q, ok := list[0].(map[string]any); ok {
			if s, ok := q["question"].(string); ok {
				return firstLine(s)
			}
		}
	}
	var best string // the same one each time: a map has no order
	for k, v := range a.Input {
		if s, ok := v.(string); ok && s != "" && (best == "" || k < best) {
			best = k
		}
	}
	return firstLine(a.Input.Str(best))
}

// Detail is the call's input as text, to show above its result.
func (a *Activity) Detail() string {
	switch a.Name {
	case "Bash":
		return "$ " + a.Input.Str("command")
	case "Edit", "Write", "MultiEdit", "Read":
		return "" // the diff or the content says it
	case "Agent", "Task":
		return a.Input.Str("prompt")
	}
	return a.Input.Lines()
}

// Short is a path from cwd, else from the home folder.
func Short(path, cwd string) string {
	if cwd != "" {
		if rest, ok := strings.CutPrefix(path, strings.TrimRight(cwd, "/")+"/"); ok {
			return rest
		}
	}
	return ShortPath(path)
}

// ShortPath is a path with ~ for the home folder.
func ShortPath(path string) string {
	if path == "" {
		return "?"
	}
	if path == Home {
		return "~"
	}
	if rest, ok := strings.CutPrefix(path, Home+"/"); ok {
		return "~/" + rest
	}
	return path
}

// Base is a folder's or file's own name.
func Base(path string) string { return filepath.Base(path) }
