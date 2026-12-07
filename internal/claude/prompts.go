package claude

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const promptBytes = 2 << 20 // the end of Claude Code's history.jsonl that is read

// Pasted is the placeholder of a long paste: "[Pasted text #1 +20 lines]".
var Pasted = regexp.MustCompile(`\[Pasted text #(\d+)(?: \+\d+ lines)?\]`)

// OldPrompt is an earlier prompt.
type OldPrompt struct {
	Text    string
	Time    time.Time
	Project string
	Session string
}

// OldPrompts are the prompts in Claude Code's history, newest first, with what was pasted in
// place of its placeholder. cut: there are older ones.
func OldPrompts(account string) (out []OldPrompt, cut bool) {
	dir := ConfigDir(account)
	f, err := os.Open(filepath.Join(dir, "history.jsonl"))
	if err != nil {
		return nil, false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, false
	}
	data, cut := readTail(f, st.Size(), promptBytes)
	for _, line := range slices.Backward(bytes.Split(data, []byte("\n"))) {
		var d struct {
			Display   string
			Timestamp int64
			Project   string
			SessionID string                                           `json:"sessionId"`
			Pasted    map[string]struct{ Content, ContentHash string } `json:"pastedContents"`
		}
		if decode(line, &d) != nil || d.Display == "" {
			continue
		}
		text := Pasted.ReplaceAllStringFunc(d.Display, func(m string) string {
			p := d.Pasted[Pasted.FindStringSubmatch(m)[1]]
			if p.Content != "" {
				return p.Content
			}
			if p.ContentHash != "" {
				if b, err := os.ReadFile(filepath.Join(dir, "paste-cache", filepath.Base(p.ContentHash)+".txt")); err == nil {
					return string(b)
				}
			}
			return m
		})
		out = append(out, OldPrompt{text, time.UnixMilli(d.Timestamp), d.Project, d.SessionID})
	}
	return out, cut
}

// FolderPrompts are the ones Up goes through, newest first: this session's, then the others
// typed in its folder, as in the terminal. mine is how many are this session's.
func FolderPrompts(account, folder, session string) (out []string, mine int) {
	all, _ := OldPrompts(account)
	add := func(own bool) {
		start := len(out)
		for _, p := range all {
			if p.Project == folder && (p.Session == session) == own && (len(out) == start || out[len(out)-1] != p.Text) {
				out = append(out, p.Text)
			}
		}
	}
	add(true)
	mine = len(out)
	add(false)
	return out, mine
}

// RememberPrompt adds a prompt to Claude Code's history, so that Up finds it in the terminal too.
func RememberPrompt(account, folder, session, text string) {
	line, err := json.Marshal(map[string]any{"display": text, "pastedContents": map[string]any{},
		"timestamp": time.Now().UnixMilli(), "project": folder, "sessionId": session})
	if err != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(ConfigDir(account), "history.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	f.Write(append(line, '\n'))
}

// Ranked are the items that match: those with q in them first, then those with its letters in
// order, as Claude Code does.
func Ranked[T any](items []T, q string, key func(T) string) []T {
	if q == "" {
		return items
	}
	q = strings.ToLower(q)
	var exact, loose []T
	for _, it := range items {
		k := strings.ToLower(key(it))
		if strings.Contains(k, q) {
			exact = append(exact, it)
		} else if subsequence(k, q) {
			loose = append(loose, it)
		}
	}
	return append(exact, loose...)
}

// RankedNames are the names of commands or files that match, as Ranked, but those where q
// starts the name come first, then those where it starts a part of it.
func RankedNames[T any](items []T, q string, key func(T) string) []T {
	out := slices.Clone(Ranked(items, q, key))
	if q == "" {
		return out
	}
	q = strings.ToLower(q)
	place := func(it T) int {
		k := strings.ToLower(key(it))
		if strings.HasPrefix(k, q) {
			return 0
		}
		for _, sep := range []string{"/", ":", "-", "_", ".", " "} {
			if strings.Contains(k, sep+q) {
				return 1
			}
		}
		return 2
	}
	slices.SortStableFunc(out, func(a, b T) int { return place(a) - place(b) })
	return out
}

func subsequence(text, q string) bool {
	for _, r := range q {
		i := strings.IndexRune(text, r)
		if i < 0 {
			return false
		}
		text = text[i+len(string(r)):]
	}
	return true
}

const maxFiles = 20_000

// ProjectFiles are the folders and files under cwd: git's list in a repository, else what is there.
func ProjectFiles(cwd string) []string {
	files := gitFiles(cwd, 3*time.Second)
	files = files[:min(len(files), maxFiles)]
	if len(files) == 0 {
		skip := []string{"node_modules", "vendor", "__pycache__", "dist", "build", "target"}
		filepath.WalkDir(cwd, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if path != cwd && (strings.HasPrefix(d.Name(), ".") || slices.Contains(skip, d.Name())) {
					return filepath.SkipDir
				}
				return nil
			}
			if rel, err := filepath.Rel(cwd, path); err == nil {
				files = append(files, rel)
			}
			if len(files) >= maxFiles {
				return filepath.SkipAll
			}
			return nil
		})
	}
	seen := map[string]bool{}
	var dirs []string
	for _, f := range files {
		if d := filepath.Dir(f); d != "." && !seen[d] {
			seen[d] = true
			dirs = append(dirs, d+"/")
		}
	}
	slices.Sort(dirs)
	return append(dirs, files...)
}

func gitFiles(dir string, limit time.Duration) []string {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	return strings.FieldsFunc(string(out), func(r rune) bool { return r == 0 })
}

// PastePlaceholder is what stands for a long paste.
func PastePlaceholder(n, lines int) string {
	s := "[Pasted text #" + strconv.Itoa(n)
	if lines > 0 {
		s += " +" + strconv.Itoa(lines) + " lines"
	}
	return s + "]"
}
