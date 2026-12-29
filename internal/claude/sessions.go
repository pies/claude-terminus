package claude

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// SessionInfo is what a transcript (~/.claude/projects/<dir>/<session-id>.jsonl) says of its
// session.
type SessionInfo struct {
	Color  string    // of the prompt (/color)
	ID     string    `json:"id"`
	Path   string    `json:"path"`
	Time   time.Time `json:"time"`
	Size   int64     `json:"size"`
	Cwd    string    `json:"cwd"`
	Title  string    `json:"title"`
	Prompt string    `json:"prompt"` // the first line of the first one
}

func (i *SessionInfo) DisplayTitle() string {
	for _, s := range []string{i.Title, i.Prompt} {
		if s != "" {
			return s
		}
	}
	return "(untitled)"
}

const (
	headLines = 400
	tailBytes = 2 << 20
)

// FindTranscript is the path of a session's transcript, or "".
func FindTranscript(id string) string {
	if id == "" {
		return ""
	}
	found, _ := filepath.Glob(filepath.Join(ProjectsDir, "*", id+".jsonl"))
	if len(found) == 0 {
		return ""
	}
	return found[0]
}

type record struct {
	Type          string          `json:"type"`
	Cwd           string          `json:"cwd"`
	Timestamp     time.Time       `json:"timestamp"`
	IsMeta        bool            `json:"isMeta"`
	IsSidechain   bool            `json:"isSidechain"`
	IsCompact     bool            `json:"isCompactSummary"`
	CustomTitle   string          `json:"customTitle"`
	AITitle       string          `json:"aiTitle"`
	Color         string          `json:"agentColor"`
	UUID          string          `json:"uuid"`
	Message       *APIMessage     `json:"message"`
	ToolUseResult json.RawMessage `json:"toolUseResult"`
	pos           int64           // where its line starts in the file
}

// ReadInfo reads the start and the end of a transcript.
func ReadInfo(path string) (*SessionInfo, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	info := &SessionInfo{ID: strings.TrimSuffix(filepath.Base(path), ".jsonl"), Path: path, Time: st.ModTime(), Size: st.Size()}
	br := bufio.NewReaderSize(f, 64*1024)
	for range headLines {
		line, err := br.ReadBytes('\n')
		var r record
		if len(line) > 0 && decode(line, &r) == nil {
			if info.Cwd == "" {
				info.Cwd = r.Cwd
			}
			if info.Prompt == "" && r.Type == "user" && !r.IsMeta && !r.IsSidechain && r.Message != nil {
				info.Prompt = promptLine(r.Message.Content)
			}
		}
		if err != nil || info.Cwd != "" && info.Prompt != "" {
			break
		}
	}
	tail, _ := readTail(f, st.Size(), tailBytes)
	var aiTitle string
	rows := bytes.Split(tail, []byte("\n"))
	for _, line := range slices.Backward(rows) {
		if !bytes.Contains(line, []byte(`-title"`)) {
			continue
		}
		var r record
		if decode(line, &r) != nil {
			continue
		}
		if r.Type == "custom-title" && r.CustomTitle != "" {
			info.Title = r.CustomTitle
			break
		}
		if r.Type == "ai-title" && aiTitle == "" {
			aiTitle = r.AITitle
		}
	}
	if info.Title == "" {
		info.Title = aiTitle
	}
	for _, line := range slices.Backward(rows) {
		var r record
		if bytes.Contains(line, []byte(`"agent-color"`)) && decode(line, &r) == nil && r.Type == "agent-color" {
			info.Color = r.Color
			break
		}
	}
	return info, nil
}

// readTail reads the last n bytes, from the start of a line. cut: there was more before.
func readTail(f *os.File, size, n int64) (data []byte, cut bool) {
	start := max(0, size-n)
	data, _ = io.ReadAll(io.NewSectionReader(f, start, size-start))
	if start > 0 {
		_, data, _ = bytes.Cut(data, []byte("\n"))
	}
	return data, start > 0
}

func promptLine(c Content) string {
	for _, b := range c.Blocks {
		if b.Type == "text" {
			text := strings.TrimSpace(b.Text)
			if strings.HasPrefix(text, "<") {
				return ""
			}
			if r := []rune(firstLine(text)); len(r) > 200 {
				return string(r[:200])
			}
			return firstLine(text)
		}
	}
	return ""
}

// SessionIndex is every session, newest first. What was read is kept and only read again when
// the transcript changed.
func SessionIndex(limit int) []*SessionInfo {
	cacheFile := filepath.Join(CacheHome(), "terminus", "index.json")
	var cached []*SessionInfo
	ReadJSON(cacheFile, &cached)
	known := map[string]*SessionInfo{}
	for _, i := range cached {
		known[i.Path] = i
	}
	paths, _ := filepath.Glob(filepath.Join(ProjectsDir, "*", "*.jsonl"))
	type file struct {
		path string
		st   os.FileInfo
	}
	var files []file
	for _, p := range paths {
		if st, err := os.Stat(p); err == nil {
			files = append(files, file{p, st})
		}
	}
	slices.SortFunc(files, func(a, b file) int { return b.st.ModTime().Compare(a.st.ModTime()) })
	files = files[:min(limit, len(files))]
	var all, shown []*SessionInfo
	changed := len(files) != len(cached)
	for _, f := range files {
		i := known[f.path]
		if i == nil || !i.Time.Equal(f.st.ModTime()) || i.Size != f.st.Size() {
			changed = true
			var err error
			if i, err = ReadInfo(f.path); err != nil {
				continue
			}
		}
		all = append(all, i)
		if i.Title != "" || i.Prompt != "" {
			shown = append(shown, i)
		}
	}
	if changed {
		if data, err := json.Marshal(all); err == nil {
			WriteFile(cacheFile, data, 0o600)
		}
	}
	return shown
}

// Holder is a running claude that has a session open.
type Holder struct {
	Pid       int    `json:"pid"`
	SessionID string `json:"sessionId"`
	Kind      string `json:"kind"`
	JobID     string `json:"jobId"`
	Name      string `json:"name"`
	dir       string // the account's
}

// HeldBy finds the claude that has this session open, e.g. in a terminal: two on one session
// would both write its transcript. A background job is one too (JobID is set then).
func HeldBy(id, account string) *Holder {
	dirs := []string{filepath.Join(ConfigDir(account), "sessions")}
	if account != "" {
		dirs = append(dirs, filepath.Join(mainDir, "sessions"))
	}
	for _, dir := range dirs {
		files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
		for _, f := range files {
			// They are named by the process, and thousands may be left of ones that are gone.
			if pid, err := strconv.Atoi(strings.TrimSuffix(filepath.Base(f), ".json")); err == nil && syscall.Kill(pid, 0) != nil {
				continue
			}
			var h Holder
			if ReadJSON(f, &h) && h.SessionID == id && h.Pid > 0 && syscall.Kill(h.Pid, 0) == nil {
				h.dir = filepath.Dir(dir)
				return &h
			}
		}
	}
	return nil
}

// StopJob ends a background job, which keeps its conversation. It takes a moment.
func (h *Holder) StopJob() error {
	cmd := exec.Command(Shell(), "-lc", "exec claude stop "+ShellQuote(h.JobID))
	cmd.Env = os.Environ()
	if h.dir != mainDir {
		cmd.Env = append(cmd.Env, "CLAUDE_CONFIG_DIR="+h.dir)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	for range 50 {
		if syscall.Kill(h.Pid, 0) != nil {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("process %d is still running", h.Pid)
}

// Ago is "5 min ago".
func Ago(t time.Time) string {
	d := time.Since(t)
	switch {
	case d >= 24*time.Hour:
		return fmt.Sprintf("%d d ago", int(d.Hours()/24))
	case d >= time.Hour:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	case d >= time.Minute:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	}
	return "just now"
}

// ShortAgo is "now", "5m", "3h", "2d" or "Nov 3".
func ShortAgo(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	case d < 7*24*time.Hour:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
	return t.Local().Format("Jan 2")
}
