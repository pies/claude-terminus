package shared

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"claude-terminus/internal/claude"
)

// Claude's memory of a project is in a folder named after the project's path:
// projects/-home-me-work-shop/memory. Its notes are items named after the path from the home folder,
// "memory/~-work-shop/tea.md", as that has another name on another computer. A repository that is in
// another folder there is found by where it came from (Projects, Match).

var (
	memoryItem = regexp.MustCompile(`^memory/(~?[A-Za-z0-9-]*)/([^/\\\x00-\x1f]+)$`)
	notAlnum   = regexp.MustCompile(`[^A-Za-z0-9]`)
)

const (
	memoryIndex = "MEMORY.md"
	repoAgain   = 10 * time.Minute
)

func slug(path string) string { return notAlnum.ReplaceAllString(path, "-") }

func (s *Store) project(folder string) string {
	home := slug(s.Home)
	if rest, ok := strings.CutPrefix(folder, home); ok && (rest == "" || rest[0] == '-') {
		return "~" + rest
	}
	return folder
}

// at is where an item's file or folder is.
func (s *Store) at(name string) string {
	if m := memoryItem.FindStringSubmatch(name); m != nil {
		folder := m[1]
		if rest, ok := strings.CutPrefix(folder, "~"); ok {
			folder = slug(s.Home) + rest
		}
		return filepath.Join(s.Dir, "projects", folder, "memory", m[2])
	}
	return filepath.Join(s.Dir, filepath.FromSlash(name))
}

func ownNote(project, file string) bool {
	return project == "" || strings.HasPrefix(project, "-tmp") || own("memory", file)
}

// memory lists the notes of all projects.
func (s *Store) memory() (names []string, err error) {
	if set, _ := s.settings(); slices.ContainsFunc(set, func(p pair) bool { return p.key == "autoMemoryDirectory" }) {
		return nil, errors.New("Memory is in another folder here")
	}
	folders, err := os.ReadDir(filepath.Join(s.Dir, "projects"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	for _, f := range folders {
		notes, _ := os.ReadDir(filepath.Join(s.Dir, "projects", f.Name(), "memory"))
		for _, n := range notes {
			name := "memory/" + s.project(f.Name()) + "/" + n.Name()
			if n.Type().IsRegular() && check(name) == nil {
				names = append(names, name)
			}
		}
	}
	return names, nil
}

// Projects are the repositories here that Claude was used in: where each came from, by project.
func (s *Store) Projects() map[string]string {
	s.repoMu.Lock()
	defer s.repoMu.Unlock()
	if s.Folders == nil {
		return nil
	}
	if s.repos != nil && time.Since(s.reposAt) < repoAgain {
		return s.repos
	}
	out := map[string]string{}
	for _, f := range s.Folders() {
		if st, err := os.Stat(filepath.Join(f, ".git")); err != nil || !st.IsDir() { // not of its worktrees
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		url, err := exec.CommandContext(ctx, "git", "-C", f, "config", "--get", "remote.origin.url").Output()
		cancel()
		if from := repoFrom(string(url)); err == nil && from != "" {
			out[s.project(slug(f))] = from
		}
	}
	s.repos, s.reposAt = out, time.Now()
	return out
}

// Reset has it look for the repositories again.
func (s *Store) Reset(folders func() []string) {
	s.repoMu.Lock()
	defer s.repoMu.Unlock()
	s.Folders, s.repos = folders, nil
}

// repoFrom is the same for all ways to write an address: "host/me/shop".
func repoFrom(url string) string {
	url = strings.TrimSpace(url)
	at, scheme := url, false
	if _, rest, ok := strings.Cut(url, "://"); ok {
		at, scheme = rest, true
	}
	if _, rest, ok := strings.Cut(at, "@"); ok {
		at = rest
	}
	host, path, ok := strings.Cut(at, "/")
	if h, p, colon := strings.Cut(at, ":"); colon && !scheme && !strings.Contains(h, "/") {
		host, path, ok = h, p, true
	}
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	if !ok || path == "" || !strings.Contains(host, ".") || strings.HasPrefix(host, ".") {
		return "" // such as a folder
	}
	return strings.ToLower(host) + "/" + path
}

// Match finds the projects that are in another folder there: there's name for each of here's.
func Match(here, there map[string]string) map[string]string {
	once := func(m map[string]string) map[string]string { // from where → project
		out := map[string]string{}
		for p, from := range m {
			if _, twice := out[from]; twice {
				p = ""
			}
			out[from] = p
		}
		return out
	}
	out := map[string]string{}
	b := once(there)
	for from, p := range once(here) {
		if q := b[from]; p != "" && q != "" && p != q && here[q] == "" && there[p] == "" {
			out[p] = q
		}
	}
	return out
}

// Translate names a note as the other computer does, with what Match gave.
func Translate(name string, projects map[string]string) string {
	if m := memoryItem.FindStringSubmatch(name); m != nil && projects[m[1]] != "" {
		return "memory/" + projects[m[1]] + "/" + m[2]
	}
	return name
}

// Named are there's items by here's names.
func Named(there, projects map[string]string) map[string]string {
	back, taken := map[string]string{}, map[string]bool{}
	for p, q := range projects {
		back[q], taken[p] = p, true
	}
	out := map[string]string{}
	for name, h := range there {
		if m := memoryItem.FindStringSubmatch(name); m != nil && taken[m[1]] {
			continue // from when the repository wasn't there yet
		}
		out[Translate(name, back)] = h
	}
	return out
}

// Merge has what both indexes of a project's memory say. ok: it is such an item.
func Merge(name string, here, there *Content) (c *Content, ok bool) {
	m := memoryItem.FindStringSubmatch(name)
	if m == nil || m[2] != memoryIndex || len(here.Files) != 1 || len(there.Files) != 1 {
		return nil, false
	}
	all := lines(here.Files[0].Data)
	for _, l := range lines(there.Files[0].Data) {
		if strings.TrimSpace(l) != "" && !slices.Contains(all, l) {
			all = append(all, l)
		}
	}
	return &Content{Files: []File{{Data: []byte(strings.Join(all, "\n") + "\n"), Run: here.Files[0].Run}}}, true
}

func usedFolders() []string {
	var out []string
	for _, i := range claude.SessionIndex(2000) {
		if i.Cwd != "" && !slices.Contains(out, i.Cwd) {
			out = append(out, i.Cwd)
		}
	}
	return out
}
