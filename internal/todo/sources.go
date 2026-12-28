package todo

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"claude-terminus/internal/claude"
)

// Config says what a list is made from.
type Config struct {
	Project string `json:"-"`      // whose list it is; "": the app's
	Folder  string `json:"folder"` // of the work: the sessions in it count
	Source  string `json:"source"` // the user's own list, only ever read
	Target  string `json:"target"` // Claude's
	Vault   string `json:"vault"`  // a folder with other notes
	About   string `json:"about"`  // who the user is, for the prompt
	Model   string `json:"model"`
	GitLab  bool   `json:"gitlab"` // read merge requests, through the glab command
	// Jira, through the twg command: the user's open tasks, and those finished in the last 7
	// days. Statuses that leave nothing to do, besides those Jira calls done.
	OpenTasks     string   `json:"open_tasks"`
	FinishedTasks string   `json:"finished_tasks"`
	NotMine       []string `json:"not_mine"`
	// Paused while the app with this name on D-Bus runs: it keeps the same list.
	PausedBy string `json:"paused_by"`
	// The state file of that app: with it, only while one of its windows has a To Do tab.
	PausedState string `json:"paused_state"`
	// The list that it keeps, if that isn't always this one.
	PausedTarget string  `json:"paused_target"`
	other        *Config // these three as they are in the settings
	Import       string  `json:"import"` // its state, to go on from
}

func configFile() string { return filepath.Join(claude.ConfigHome(), "claude-terminus", "todo.json") }

// ownList names the app's list when the settings don't. (Those from before the list was apart from
// the user's notes do: its name was a file next to them.)
func ownList() string { return filepath.Join(dir(), "list.md") }

// LoadConfig is the app's list. There always is one, with or without notes of the user's own.
func LoadConfig() *Config {
	c := &Config{}
	claude.ReadJSON(configFile(), c)
	for _, p := range []*string{&c.Folder, &c.Source, &c.Target, &c.Vault, &c.Import, &c.PausedState, &c.PausedTarget} {
		if rest, ok := strings.CutPrefix(*p, "~/"); ok {
			*p = filepath.Join(claude.Home, rest)
		}
	}
	c.PausedTarget = cmp.Or(c.PausedTarget, c.Target)
	c.Target = cmp.Or(c.Target, ownList())
	c.other = &Config{PausedBy: c.PausedBy, PausedState: c.PausedState, PausedTarget: c.PausedTarget}
	if c.PausedTarget != c.Target { // the other app keeps another list
		c.PausedBy, c.PausedState, c.Import = "", "", ""
	}
	c.About, c.Model = cmp.Or(c.About, "a software developer"), cmp.Or(c.Model, "sonnet")
	return c
}

const ofClaude = "-claude"

// Files are the user's list and Claude's for a file that was chosen: "todo.md" is only read,
// and Claude's is "todo-claude.md" next to it. Either can be chosen.
func Files(chosen string) (source, target string) {
	ext := filepath.Ext(chosen)
	stem := strings.TrimSuffix(chosen, ext)
	if own, ok := strings.CutSuffix(stem, ofClaude); ok {
		return own + ext, chosen
	}
	return chosen, stem + ofClaude + ext
}

// ForProject is a list of a project's own: from its sessions and memories only.
func (c *Config) ForProject(name, folder, chosen string) *Config {
	p := &Config{About: c.About, Model: c.Model, Project: name, Folder: folder}
	p.Source, p.Target = Files(chosen)
	if o := c.other; o != nil && p.Target == o.PausedTarget {
		p.PausedBy, p.PausedState = o.PausedBy, o.PausedState
	}
	return p
}

// SetFile changes the file with the user's own notes ("": none). The list stays the same one.
func SetFile(chosen string) error {
	all := map[string]any{}
	if data, err := os.ReadFile(configFile()); err == nil {
		if err := json.Unmarshal(data, &all); err != nil {
			return fmt.Errorf("%s: %w", configFile(), err) // not to lose what is in it
		}
	}
	delete(all, "source")
	if chosen != "" {
		all["source"], _ = Files(chosen)
	}
	data, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return err
	}
	return claude.WriteFile(configFile(), append(data, '\n'), 0o600)
}

// run is what a command prints, if it can be found.
func run(timeout time.Duration, name string, args ...string) ([]byte, error) {
	path, err := exec.LookPath(name)
	if err != nil {
		path = filepath.Join(claude.Home, ".local", "bin", name)
		if _, err := os.Stat(path); err != nil {
			return nil, fmt.Errorf("the %s command was not found", name)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "JOB_TOKEN=") }) // glab would use it
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if e := (*exec.ExitError)(nil); errors.As(err, &e) {
		text := lines(strings.TrimSpace(string(e.Stderr) + "\n" + string(out)))
		err = fmt.Errorf("%s: %.300s", name, text[len(text)-1])
	}
	return out, err
}

// --- Jira ------------------------------------------------------------------------------

type named struct {
	Name string `json:"name"`
}

type Issue struct {
	Key     string `json:"key"`
	Summary string `json:"summary"`
	URL     string `json:"url"`
	Updated string `json:"updated"`
	Done    string `json:"statuscategorychangedate,omitempty"`
	Type    named  `json:"issuetype"`
	Prio    named  `json:"priority"`
	Status  struct {
		Name     string `json:"name"`
		Category struct {
			Key string `json:"key"`
		} `json:"statusCategory"`
	} `json:"status"`
}

// Stage is "new", "done", or "" for anything in between.
func (c *Config) Stage(i Issue) string {
	if slices.ContainsFunc(c.NotMine, func(s string) bool { return strings.EqualFold(s, i.Status.Name) }) {
		return "done"
	}
	if k := i.Status.Category.Key; k == "new" || k == "done" {
		return k
	}
	return ""
}

func readJira(jql string) ([]Issue, error) {
	out, err := run(time.Minute, "twg", "jira", "workitem", "query", jql, "--fields",
		"summary,status,priority,issuetype,updated,statuscategorychangedate", "-n", "100")
	if err != nil {
		return nil, err
	}
	var data struct{ Issues []Issue }
	_, text, _ := strings.Cut(string(out), "{") // it may print something around the JSON
	if err := json.NewDecoder(strings.NewReader("{" + text)).Decode(&data); err != nil {
		return nil, fmt.Errorf("twg printed something that isn't JSON")
	}
	return slices.DeleteFunc(data.Issues, func(i Issue) bool { return i.Key == "" }), nil
}

func orNone(list []string) string {
	if len(list) == 0 {
		return "(none)"
	}
	return strings.Join(list, "\n")
}

func (c *Config) jiraText(issues []Issue, before map[string][3]string) string {
	var mine, rest, gone []string
	now := map[string]bool{}
	for _, i := range issues {
		now[i.Key] = true
		line := fmt.Sprintf("- %s [%s, %s, %s] %s", i.Key, i.Type.Name, i.Prio.Name, i.Status.Name, i.Summary)
		if c.Stage(i) == "done" {
			rest = append(rest, line)
		} else {
			mine = append(mine, line)
		}
	}
	for k, v := range before {
		if !now[k] {
			gone = append(gone, fmt.Sprintf("- %s %s (was %s)", k, v[1], v[0]))
		}
	}
	slices.Sort(gone)
	return "## Jira: to do\n\n" + orNone(mine) +
		"\n\n## Jira: with the tester, on stage or waiting for a release (not work for the user)\n\n" + orNone(rest) +
		"\n\n## Jira: left the user's list since the last update (done or reassigned)\n\n" + orNone(gone)
}

func (c *Config) finishedText() string {
	if c.FinishedTasks == "" {
		return ""
	}
	issues, err := readJira(c.FinishedTasks)
	list := []string{}
	if err != nil {
		list = append(list, "(could not be read)")
	}
	for _, i := range issues {
		list = append(list, fmt.Sprintf("- %.10s %s [%s] %s", cmp.Or(i.Done, i.Updated), i.Key, i.Status.Name, i.Summary))
	}
	return "## Jira: the user's tasks done or handed over in the last 7 days\n\n" + orNone(list) + "\n\n"
}

// --- GitLab ----------------------------------------------------------------------------

type gitlabMR struct {
	URL     string `json:"web_url"`
	Title   string `json:"title"`
	State   string `json:"state"`
	Draft   bool   `json:"draft"`
	Merged  string `json:"merged_at"`
	Updated string `json:"updated_at"`
	Branch  string `json:"source_branch"`
}

func glab(path string, v any) error {
	out, err := run(time.Minute, "glab", "api", path)
	if err == nil {
		err = json.Unmarshal(out, v)
	}
	return err
}

// myMergeRequests are the open ones and those merged in the last days, and the state of each.
func (c *Config) myMergeRequests() (text string, states map[string]string, mrs []gitlabMR) {
	if !c.GitLab {
		return "", nil, nil
	}
	since := time.Now().AddDate(0, 0, -firstDays).UTC().Format("2006-01-02T00:00:00Z")
	states = map[string]string{}
	var parts []string
	for _, q := range [][2]string{{"open now", "state=opened"}, {"merged in the last 7 days", "state=merged&updated_after=" + since}} {
		var got []gitlabMR
		var list []string
		if err := glab("merge_requests?scope=created_by_me&per_page=100&"+q[1], &got); err != nil {
			list = []string{"(could not be read)"}
		}
		for _, m := range got {
			if link := MR.FindStringSubmatch(m.URL); link != nil {
				states[mrName(link)] = m.State
				list = append(list, fmt.Sprintf("- %.10s %s %s (branch %s)", cmp.Or(m.Merged, m.Updated), m.URL, m.Title, m.Branch))
				mrs = append(mrs, m)
			}
		}
		parts = append(parts, "## GitLab: the user's merge requests, "+q[0]+"\n\n"+orNone(list))
	}
	return strings.Join(parts, "\n\n"), states, mrs
}

func readLinks(names []string) map[string]MergeRequest {
	found := map[string]MergeRequest{}
	for _, name := range names {
		project, number, _ := strings.Cut(name, "!")
		var m gitlabMR
		if glab("projects/"+url.PathEscape(project)+"/merge_requests/"+number, &m) == nil && m.State != "" {
			found[name] = MergeRequest{m.State, m.Title, m.Draft}
		}
	}
	return found
}

// --- sessions and notes ----------------------------------------------------------------

const (
	perSession, allSessions = 8_000, 120_000 // characters
	perNote, allNotes       = 3_500, 40_000
	vaultTodo               = 45_000
)

// Scope says which sessions are work besides those in the folder: those of its projects, and
// not those of other projects (a personal one may be anywhere).
type Scope struct{ Yes, No, Open map[string]bool }

func clip(text string, n int) string {
	if r := []rune(text); len(r) > n {
		return strings.TrimSpace(string(r[:n])) + " […]"
	}
	return text
}

func under(path string, dirs ...string) bool {
	return slices.ContainsFunc(dirs, func(d string) bool {
		return d != "" && path != "" && (path == d || strings.HasPrefix(path, d+"/"))
	})
}

// IsWork says whether a folder is part of the work.
func (c *Config) IsWork(folder string) bool { return under(folder, c.Folder, c.Vault) }

type changedFile struct {
	path string
	at   time.Time
}

func changedSince(paths []string, since time.Time) []changedFile {
	var out []changedFile
	for _, p := range paths {
		if st, err := os.Stat(p); err == nil && st.ModTime().After(since) {
			out = append(out, changedFile{p, st.ModTime()})
		}
	}
	slices.SortFunc(out, func(a, b changedFile) int { return b.at.Compare(a.at) })
	return out
}

func sessionID(path string) string { return strings.TrimSuffix(filepath.Base(path), ".jsonl") }

var notAlnum = regexp.MustCompile(`[^A-Za-z0-9]`)

func (c *Config) workFiles(since time.Time, scope Scope) (transcripts, notes []changedFile) {
	files, _ := filepath.Glob(filepath.Join(claude.ProjectsDir, "*", "*.jsonl"))
	files = slices.DeleteFunc(files, func(p string) bool { return scope.No[sessionID(p)] })
	var texts []string
	if c.Folder != "" {
		memories, _ := filepath.Glob(filepath.Join(claude.ProjectsDir, notAlnum.ReplaceAllString(c.Folder, "-")+"*", "memory", "*.md"))
		texts = slices.DeleteFunc(memories, func(p string) bool { return filepath.Base(p) == "MEMORY.md" })
	}
	if c.Vault != "" {
		filepath.WalkDir(c.Vault, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() && strings.HasPrefix(d.Name(), ".") {
				return fs.SkipDir
			}
			if strings.HasSuffix(p, ".md") && p != c.vaultTodo() {
				texts = append(texts, p)
			}
			return nil
		})
	}
	return changedSince(files, since), changedSince(texts, since)
}

func (c *Config) vaultTodo() string { return filepath.Join(c.Vault, "TODO.md") }

func (c *Config) isWorkSession(path string, scope Scope) (*claude.SessionInfo, bool) {
	info, err := claude.ReadInfo(path)
	return info, err == nil && (scope.Yes[sessionID(path)] || c.IsWork(info.Cwd))
}

const perList, allLists = 8_000, 40_000

// folderLists are the TODO.md files in the folder, and up to two levels below it.
func (c *Config) folderLists() (out []string) {
	if c.Folder == "" {
		return nil
	}
	for _, sub := range []string{"", "*", "*/*"} {
		found, _ := filepath.Glob(filepath.Join(c.Folder, sub, "[Tt][Oo][Dd][Oo].md"))
		for _, p := range found {
			if rel, _ := filepath.Rel(c.Folder, p); !strings.HasPrefix(rel, ".") && !strings.Contains(rel, "/.") &&
				!strings.Contains(rel, "node_modules/") && !strings.Contains(rel, "vendor/") && c.isOther(p) {
				out = append(out, p)
			}
		}
	}
	return out
}

// isOther says that a TODO.md is none of the files that are read anyway.
func (c *Config) isOther(path string) bool {
	return path != c.Source && path != c.Target && (c.Vault == "" || path != c.vaultTodo())
}

// listsOf are the TODO.md files of the project that a folder is in: up to its repository.
func (c *Config) listsOf(dir string) (out []string) {
	for ; dir != claude.Home && dir != "/" && dir != "." && dir != ""; dir = filepath.Dir(dir) {
		found, _ := filepath.Glob(filepath.Join(dir, "[Tt][Oo][Dd][Oo].md"))
		out = append(out, slices.DeleteFunc(found, func(p string) bool { return !c.isOther(p) })...)
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return out
		}
	}
	return out
}

// projectLists is what is open in the TODO.md files of the projects that are worked on.
func (c *Config) projectLists(scope Scope) string {
	paths := c.folderLists()
	recent, _ := c.workFiles(time.Now().AddDate(0, 0, -firstDays), scope)
	seen := map[string]bool{}
	for _, f := range recent {
		if info, ok := c.isWorkSession(f.path, scope); ok && !seen[info.Cwd] {
			seen[info.Cwd] = true
			paths = append(paths, c.listsOf(info.Cwd)...)
		}
	}
	slices.Sort(paths)
	var parts []string
	total := 0
	for _, f := range changedSince(slices.Compact(paths), time.Time{}) { // the latest first
		text := openItems(read(f.path))
		if text == "" {
			continue
		}
		if text = clip(text, perList); total+len(text) > allLists {
			break
		}
		total += len(text)
		parts = append(parts, fmt.Sprintf("### %s, changed %s\n%s", claude.ShortPath(f.path), f.at.Format("2006-01-02"), text))
	}
	if parts == nil {
		return ""
	}
	return "## Open in the projects' TODO.md files\n\n" + strings.Join(parts, "\n\n") + "\n\n"
}

var (
	heading = regexp.MustCompile(`^(#+)\s+(.*)$`)
	doneRE  = regexp.MustCompile(`(?i)^\W*(done|finished|completed|zrobione|gotowe)\b`)
	tickRE  = regexp.MustCompile(`^(\s*)(?:[-*+]|\d+[.)])\s+(?:\[[xX]\]|~~)`)
)

// openItems leaves out what is done: ticked items with what is below them, and sections
// called "Done".
func openItems(text string) string {
	var out []string
	section, item := 0, -1 // the level of a done heading, and the indent of a done item
	for _, l := range lines(text) {
		l = tidy(l)
		if m := heading.FindStringSubmatch(l); m != nil {
			if item = -1; section == 0 || len(m[1]) <= section {
				if section = 0; doneRE.MatchString(m[2]) {
					section = len(m[1])
				}
			}
		}
		indent := len(l) - len(strings.TrimLeft(l, " "))
		if l == "" || section > 0 || item >= 0 && indent > item {
			continue
		}
		if item = -1; tickRE.MatchString(l) {
			item = indent
			continue
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

// newWork says whether something happened since then.
func (c *Config) newWork(since time.Time, scope Scope) bool {
	files, notes := c.workFiles(since, scope)
	return len(notes) > 0 || len(changedSince(c.folderLists(), since)) > 0 || c.Vault != "" && len(changedSince([]string{c.vaultTodo()}, since)) > 0 ||
		slices.ContainsFunc(files, func(f changedFile) bool { _, ok := c.isWorkSession(f.path, scope); return ok })
}

// gather is what happened since then, and where the transcripts end now.
func (c *Config) gather(since time.Time, offsets map[string]int64, scope Scope) (string, map[string]int64) {
	files, notes := c.workFiles(since, scope)
	ends := map[string]int64{}
	var parts []string
	total := 0
	for _, f := range files {
		if total > allSessions {
			break // older ones: too much for one message
		}
		info, ok := c.isWorkSession(f.path, scope)
		if !ok {
			continue
		}
		id := sessionID(f.path)
		said, end, err := claude.Talk(f.path, offsets[id])
		if err != nil {
			continue
		}
		ends[id] = end
		var talk []string
		for _, s := range said {
			if s.User {
				talk = append(talk, "Engineer: "+clip(s.Text, 700))
			} else {
				talk = append(talk, "Claude: "+clip(s.Text, 1200))
			}
		}
		if len(talk) == 0 {
			continue
		}
		text := strings.Join(talk, "\n")
		if r := []rune(text); len(r) > perSession {
			text = "[…] " + string(r[len(r)-perSession:])
		}
		total += len(text)
		open := ""
		if scope.Open[id] {
			open = " (open now)"
		}
		parts = append(parts, fmt.Sprintf("### Session %q%s, folder %s, last active %s\n%s", info.DisplayTitle(), open,
			claude.ShortPath(info.Cwd), f.at.Format("2006-01-02 15:04"), text))
	}
	out := "## Sessions since the last update\n\n"
	if len(parts) == 0 {
		out += "(nothing new)"
	}
	out += strings.Join(parts, "\n\n")
	parts, total = nil, 0
	for _, f := range notes {
		data, _ := os.ReadFile(f.path)
		text := clip(string(data), perNote)
		if total += len(text); total > allNotes {
			break
		}
		kind, name := "Memory", strings.TrimSuffix(filepath.Base(f.path), ".md")
		if under(f.path, c.Vault) {
			kind = "Vault note"
			name, _ = filepath.Rel(c.Vault, f.path)
		}
		parts = append(parts, fmt.Sprintf("### %s %s\n%s", kind, name, text))
	}
	out += "\n\n## Memories and vault notes changed since the last update\n\n"
	if len(parts) == 0 {
		out += "(none)"
	}
	out += strings.Join(parts, "\n\n")
	if c.Vault != "" && len(changedSince([]string{c.vaultTodo()}, since)) > 0 {
		out += "\n\n## Claude's notes on open tickets (vault TODO.md)\n\n" + clip(read(c.vaultTodo()), vaultTodo)
	}
	return out, ends
}

func read(path string) string {
	data, _ := os.ReadFile(path)
	return string(data)
}
