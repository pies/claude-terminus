// Package paths finds the files and folders a text names. Only those that exist count, so
// nothing else looks like a link.
package paths

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	maxLine  = 4000 // longer lines (minified code, data) are left alone
	maxWords = 12   // of a path with spaces in its names
	ends     = "\"'`<>|,;:*?=(){}[]│┃"
	keep     = 10 * time.Second // how long an answer of the file system counts
)

var (
	urlRE    = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^\s<>"'` + "`" + `]*`)
	lineRE   = regexp.MustCompile(`^(?::\d+(?:[:-]\d+)?|#L\d+(?:-L?\d+)?)`) // todo.py:12, :12:5, :12-20, #L12
	afterRE  = regexp.MustCompile(`(?::\d+(?:[:-]\d+)?|#L\d+(?:-L?\d+)?)?[.,;:!?)\]}'…]*$`)
	numberRE = regexp.MustCompile(`(?::|#L)(\d+)(?:[:-]L?\d+)?$`)
)

// Link is a path in a line: where it is (with its line number, if any) and the full path.
type Link struct {
	Start, End int
	Path       string
}

// Line is the line a path as written ("todo.py:12") points to; 0 if none.
func Line(text string) int {
	if m := numberRE.FindStringSubmatch(text); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	return 0
}

func isEnd(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune(ends, r) }

// Scan finds the paths in a line, as seen from the folder cwd.
func Scan(line, cwd string) []Link {
	if len(line) > maxLine || cwd == "" {
		return nil
	}
	urls := urlRE.FindAllStringIndex(line, -1)
	var found []Link
	for at := 0; at < len(line); {
		i := strings.IndexFunc(line[at:], func(r rune) bool { return !isEnd(r) })
		if i < 0 {
			break
		}
		start := at + i
		end := len(line)
		if i := strings.IndexFunc(line[start:], isEnd); i >= 0 {
			end = start + i
		}
		at = end
		if u := within(urls, start); u != nil {
			at = max(at, u[1])
			continue
		}
		var tries []int
		if strings.Contains(line[start:end], "/") { // names may have spaces: the longest that exists
			limit := len(line)
			for _, u := range urls {
				if u[0] > start {
					limit = u[0]
					break
				}
			}
			tries = wordEnds(line, start, end, limit)
		}
		for _, e := range append(tries, end) {
			text := line[start:e]
			short := text // "see ~/notes.md." and "(~/notes.md:12)"
			if m := afterRE.FindStringIndex(text); m != nil {
				short = text[:m[0]]
			}
			path := Find(text, cwd)
			if path == "" && short != text {
				text, path = short, Find(short, cwd)
			}
			if path == "" {
				continue
			}
			to := start + len(text)
			to += len(lineRE.FindString(line[to:]))
			found = append(found, Link{start, to, path})
			at = max(to, start+1)
			break
		}
	}
	return found
}

func within(spans [][]int, at int) []int {
	for _, s := range spans {
		if s[0] <= at && at < s[1] {
			return s
		}
	}
	return nil
}

// wordEnds are the ends of the words after the first, the farthest first.
func wordEnds(line string, start, first, limit int) []int {
	var out []int
	for i := start; i < limit && len(out) < maxWords; {
		r, n := utf8.DecodeRuneInString(line[i:])
		if strings.ContainsRune("\"`<>|*?│┃\t", r) {
			break
		}
		i += n
		if unicode.IsSpace(r) || i <= first {
			continue
		}
		if next, _ := utf8.DecodeRuneInString(line[i:]); i == len(line) || unicode.IsSpace(next) {
			out = append([]int{i}, out...)
		}
	}
	return out
}

type answer struct {
	path string
	at   time.Time
}

var (
	mu    sync.Mutex
	known = map[[2]string]answer{}
	repos = map[string]repo{}
)

type repo struct {
	root  string
	files map[string][]string // by name
	at    time.Time

	listing bool // again
}

// Find is the existing file or folder a path (without a line number) means, seen from cwd.
func Find(text, cwd string) string {
	if text == "" || strings.Contains(text, "\x00") {
		return ""
	}
	key := [2]string{text, cwd}
	mu.Lock()
	a, ok := known[key]
	mu.Unlock()
	if ok && time.Since(a.at) < keep {
		return a.path
	}
	path := find(text, cwd) // not locked: another folder's files may take a second to list
	mu.Lock()
	defer mu.Unlock()
	if len(known) > 4096 {
		clear(known)
	}
	known[key] = answer{path, time.Now()}
	return path
}

func exists(path string) bool { _, err := os.Stat(path); return err == nil }

func isFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

func find(text, cwd string) string {
	home, _ := os.UserHomeDir()
	if strings.HasPrefix(text, "/") || strings.HasPrefix(text, "~/") {
		path := text
		if strings.HasPrefix(text, "~/") {
			path = filepath.Join(home, text[2:])
		}
		if strings.Trim(path, "/") != "" && exists(path) {
			return path
		}
		return ""
	}
	bare := !strings.Contains(text, "/")
	if strings.Trim(text, "./") == "" || bare && !strings.Contains(text, ".") {
		return "" // a word, not a path
	}
	r := repoOf(cwd)
	// Claude often names files from the project's folder, also after a cd into it.
	for folder := cwd; ; folder = filepath.Dir(folder) {
		path := filepath.Join(folder, text)
		if bare && isFile(path) || !bare && exists(path) {
			return path
		}
		if folder == r.root || folder == home || folder == "/" || folder == "." ||
			r.root == "" && !strings.HasPrefix(folder, home+"/") {
			break
		}
	}
	if r.root != "" && !strings.HasPrefix(text, ".") { // "todo.py", when the project has only one
		var one string
		for _, f := range r.files[filepath.Base(text)] {
			if strings.HasSuffix(f, "/"+text) {
				if one != "" {
					return ""
				}
				one = f
			}
		}
		if path := filepath.Join(r.root, one); one != "" && exists(path) {
			return path
		}
	}
	return ""
}

// Warm lists the files of a folder's repository, so that the first Find needn't.
func Warm(folder string) { repoOf(folder) }

// repoOf is the git repository a folder is in, with its files. After a minute they are listed
// again, in the background: until then the ones from before are good enough.
func repoOf(folder string) repo {
	mu.Lock()
	r, ok := repos[folder]
	old := ok && !r.listing && time.Since(r.at) >= time.Minute
	if old {
		r.listing = true
		repos[folder] = r
	}
	mu.Unlock()
	if old {
		go list(folder)
	}
	if ok {
		return r
	}
	return list(folder)
}

func list(folder string) repo {
	r := repo{at: time.Now()}
	for dir := folder; ; dir = filepath.Dir(dir) {
		if exists(filepath.Join(dir, ".git")) {
			r.root = dir
			break
		}
		if dir == "/" || dir == "." {
			break
		}
	}
	if r.root != "" {
		r.files = map[string][]string{}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "git", "ls-files", "-z", "--cached", "--others", "--exclude-standard")
		cmd.Dir = r.root
		out, _ := cmd.Output()
		for f := range strings.SplitSeq(string(out), "\x00") {
			r.files[filepath.Base(f)] = append(r.files[filepath.Base(f)], f)
		}
	}
	mu.Lock()
	repos[folder] = r
	mu.Unlock()
	return r
}
