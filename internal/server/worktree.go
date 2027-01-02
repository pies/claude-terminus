package server

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"terminus/internal/claude"
)

// A child session works in a Git worktree of its own, on its own branch, so that it and the main
// session don't get in each other's way. When it is done, it asks for a merge, which the main
// session does: that one knows what its own work is at. The worktree goes when the child is closed
// and has nothing that isn't merged.

const (
	treesIn  = ".claude/worktrees" // in the repository; Claude Code has its own there too
	treeFile = "terminus.json"     // in the worktree's Git folder
	treeMark = "terminus-child"    // branch.<name>.…: it was made here (git branch -m takes it along)
)

// Tree is the worktree of a child session.
type Tree struct {
	Cwd        string `json:"cwd"`  // for the session
	Root       string `json:"root"` // the worktree
	Main       string `json:"main"` // the main session's ID
	MainRoot   string `json:"mainRoot"`
	Branch     string `json:"branch"` // "": none is checked out
	MainBranch string `json:"mainBranch,omitempty"`
	Ahead      int    `json:"ahead,omitempty"` // commits that the main one doesn't have
	Dirty      bool   `json:"dirty,omitempty"` // it has uncommitted changes
	MainDirty  bool   `json:"mainDirty,omitempty"`
	Asked      bool   `json:"asked,omitempty"` // the main session is yet to hear of it
	Gone       bool   `json:"gone,omitempty"`  // tree-end: it was removed
}

// treeNotes is what is kept of one, in its Git folder: it goes with it.
type treeNotes struct {
	Main string   `json:"main"`
	Root string   `json:"root"` // the main session's
	Ask  *treeAsk `json:"ask,omitempty"`
}

// treeAsk is a request to merge that the main session didn't get yet.
type treeAsk struct {
	From    string    `json:"from"` // the child's title
	Summary string    `json:"summary,omitempty"`
	Time    time.Time `json:"time"`
}

// trees makes them one at a time, and the requests to merge go out once.
type trees struct{ mu sync.Mutex }

// git runs it in a folder, and gives what it printed.
func git(dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "GIT_") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	cmd.Env = append(cmd.Env, "LC_ALL=C", "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0")
	var out, bad bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &bad
	cmd.WaitDelay = time.Second // a hook can leave something running
	if err := cmd.Run(); err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		lines := strings.Split(strings.TrimSpace(bad.String()), "\n")
		return "", fmt.Errorf("Git: %s", cmp.Or(lines[len(lines)-1], err.Error()))
	}
	return strings.TrimRight(out.String(), "\n"), nil
}

// treeAt is the root of the child's worktree that a folder is in, and its Git folder; "": none.
func treeAt(cwd string) (root, gitDir string) {
	root, _ = treePath(cwd)
	if root == "" {
		return "", ""
	}
	data, err := os.ReadFile(filepath.Join(root, ".git"))
	dir, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir: ")
	if err != nil || !ok {
		return "", ""
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(root, dir)
	}
	if _, err := os.Stat(filepath.Join(dir, treeFile)); err != nil {
		return "", "" // not one of ours
	}
	return root, dir
}

// treePath is where the worktree of a folder is by its path, and the repository that it is in.
func treePath(cwd string) (root, repo string) {
	repo, in, ok := strings.Cut(filepath.Clean(cwd), "/"+treesIn+"/")
	if !ok || repo == "" || in == "" {
		return "", ""
	}
	name, _, _ := strings.Cut(in, "/")
	return filepath.Join(repo, treesIn, name), repo
}

func readTree(gitDir string) (n treeNotes) {
	data, _ := os.ReadFile(filepath.Join(gitDir, treeFile))
	json.Unmarshal(data, &n)
	return n
}

func (n treeNotes) save(gitDir string) error {
	data, _ := json.Marshal(n)
	file := filepath.Join(gitDir, treeFile)
	if err := os.WriteFile(file+".new", data, 0o600); err != nil {
		return err
	}
	return os.Rename(file+".new", file)
}

// branchIn is what a Git folder has checked out, as its files say.
func branchIn(gitDir string) string {
	data, _ := os.ReadFile(filepath.Join(gitDir, "HEAD"))
	name, _ := strings.CutPrefix(strings.TrimSpace(string(data)), "ref: refs/heads/")
	if strings.HasPrefix(name, "ref:") || name == strings.TrimSpace(string(data)) {
		return ""
	}
	return name
}

// makeTree makes one for a child of the session main, which works in cwd. nil: cwd can have none.
func (s *Server) makeTree(cwd, main string) (*Tree, error) {
	top, err := git(cwd, "rev-parse", "--show-toplevel")
	if err != nil || top == "" {
		return nil, nil // no Git repository
	}
	if _, err := git(cwd, "rev-parse", "--verify", "-q", "HEAD"); err != nil {
		return nil, nil // nothing was committed yet
	}
	real, err := filepath.EvalSymlinks(cwd)
	if err != nil {
		return nil, err
	}
	sub, err := filepath.Rel(top, real)
	if err != nil || !filepath.IsLocal(sub) {
		sub = "."
	}
	repo := top
	if named := strings.TrimSuffix(filepath.Clean(cwd), "/"+sub); named != top { // by a link: as the project has it
		if real, err := filepath.EvalSymlinks(named); err == nil && real == top {
			repo = named
		}
	}
	if root, in := treePath(repo); root != "" { // a child's child: its worktree goes beside that one
		repo = in
	}
	s.trees.mu.Lock()
	defer s.trees.mu.Unlock()
	b := make([]byte, 3)
	rand.Read(b)
	root := filepath.Join(repo, treesIn, "child-"+hex.EncodeToString(b))
	if err := addTree(top, root, treeNotes{Main: main, Root: top}); err != nil {
		return nil, err
	}
	t := &Tree{Cwd: root}
	if in := filepath.Join(root, sub); claude.IsDir(in) {
		t.Cwd = in
	}
	err = t.look()
	return t, err
}

// addTree adds the worktree root, for a branch of the same name, where from is.
func addTree(from, root string, n treeNotes) error {
	common, err := git(from, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return err
	}
	if _, err := git(from, "check-ignore", "-q", root); err != nil { // Git is not to show it as new files
		file := filepath.Join(common, "info", "exclude")
		had, _ := os.ReadFile(file)
		if len(had) > 0 && !bytes.HasSuffix(had, []byte("\n")) {
			had = append(had, '\n')
		}
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(file, append(had, "/"+treesIn+"/\n"...), 0o644); err != nil {
			return err
		}
	}
	branch := filepath.Base(root)
	args := []string{"worktree", "add", "-f", "-b", branch, root, "HEAD"} // (-f: also if its folder was deleted)
	if _, err := git(from, "rev-parse", "--verify", "-q", "refs/heads/"+branch); err == nil {
		args = []string{"worktree", "add", "-f", root, branch} // it was kept
	}
	if _, err := git(from, args...); err != nil {
		return err
	}
	dir, err := git(root, "rev-parse", "--absolute-git-dir")
	if err == nil {
		err = n.save(dir)
	}
	if err == nil {
		_, err = git(root, "config", "branch."+branch+"."+treeMark, "true")
	}
	if err != nil {
		git(from, "worktree", "remove", root)
		return err
	}
	// What the user allowed in this project is in a file that Git doesn't have.
	const allowed = ".claude/settings.local.json"
	if data, err := os.ReadFile(filepath.Join(n.Root, allowed)); err == nil {
		to := filepath.Join(root, allowed)
		if _, err := git(root, "check-ignore", "-q", to); err == nil && os.MkdirAll(filepath.Dir(to), 0o755) == nil {
			os.WriteFile(to, data, 0o600)
		}
	}
	return nil
}

// ChildFolder is whether a folder is, by its path, in the worktree of a child session.
func ChildFolder(cwd string) bool {
	root, _ := treePath(cwd)
	return strings.HasPrefix(filepath.Base(root), "child-")
}

// remakeTree brings back the worktree of a child that was closed, and is opened again.
func (s *Server) remakeTree(cwd string) {
	root, repo := treePath(cwd)
	if !ChildFolder(cwd) || claude.IsDir(root) || !claude.IsDir(repo) {
		return
	}
	s.trees.mu.Lock()
	defer s.trees.mu.Unlock()
	n := treeNotes{Root: repo}
	kept := closedTree(repo, root)
	if data, err := os.ReadFile(kept); err == nil {
		json.Unmarshal(data, &n)
	}
	from := repo
	if claude.IsDir(n.Root) {
		from = n.Root
	}
	if addTree(from, root, n) == nil {
		os.Remove(kept)
		os.MkdirAll(cwd, 0o755) // (a folder can be gone from the repository)
	}
}

// closedTree is the file with what is kept of a worktree that was removed, in case its session is
// opened again; "": none.
func closedTree(repo, root string) string {
	common, err := git(repo, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return ""
	}
	return filepath.Join(common, "terminus-closed", filepath.Base(root)+".json")
}

// look finds how it is now, from t.Cwd.
func (t *Tree) look() error {
	root, dir := treeAt(t.Cwd)
	if root == "" {
		return errors.New("This is not the worktree of a child session")
	}
	n := readTree(dir)
	if !claude.IsDir(n.Root) { // it was another child's worktree, which is merged and gone
		_, n.Root = treePath(root)
	}
	t.Root, t.Main, t.MainRoot, t.Branch, t.Asked = root, n.Main, n.Root, branchIn(dir), n.Ask != nil
	t.Ahead, t.MainBranch = 0, ""
	status, err := git(root, "status", "--porcelain")
	if err != nil {
		return err
	}
	t.Dirty = status != ""
	status, err = git(n.Root, "status", "--porcelain", "-uno")
	if err != nil {
		return err
	}
	t.MainDirty = status != ""
	t.MainBranch, _ = git(n.Root, "symbolic-ref", "-q", "--short", "HEAD")
	head, err := git(n.Root, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	count, err := git(root, "rev-list", "--count", head+"..HEAD")
	if err != nil {
		return err
	}
	t.Ahead, err = strconv.Atoi(count)
	if err != nil || t.Ahead == 0 {
		return err
	}
	// A rebase or cherry-pick makes other commits of the same changes. (A merge can have changes too,
	// which this doesn't compare.)
	merges, err := git(root, "rev-list", "--count", "--merges", head+"..HEAD")
	if err != nil || merges != "0" {
		return err
	}
	left, err := git(root, "rev-list", "--count", "--cherry-pick", "--right-only", head+"...HEAD")
	if err != nil {
		return err
	}
	t.Ahead, err = strconv.Atoi(left)
	return err
}

// endTree removes the worktree of a closed child, if all of it is merged and no session uses it.
func (s *Server) endTree(cwd string) (*Tree, error) {
	t := &Tree{Cwd: cwd}
	s.trees.mu.Lock()
	defer s.trees.mu.Unlock()
	if err := t.look(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	all := slices.Clone(s.sessions)
	s.mu.Unlock()
	for _, h := range all {
		h.mu.Lock()
		used := !h.closed && inFolder(t.Root, h.s.Cwd)
		h.mu.Unlock()
		if used {
			return t, nil
		}
	}
	if t.Dirty || t.Ahead > 0 || t.Branch == "" {
		return t, nil
	}
	ours, _ := git(t.Root, "config", "--get", "branch."+t.Branch+"."+treeMark)
	if _, err := git(t.MainRoot, "worktree", "remove", t.Root); err != nil { // (it looks for changes once more)
		return t, err
	}
	t.Gone = true
	if kept := closedTree(t.MainRoot, t.Root); kept != "" {
		data, _ := json.Marshal(treeNotes{Main: t.Main, Root: t.MainRoot})
		os.MkdirAll(filepath.Dir(kept), 0o755)
		os.WriteFile(kept, data, 0o600)
	}
	if ours == "true" {
		if _, err := git(t.MainRoot, "branch", "-D", t.Branch); err != nil {
			return t, err
		}
	}
	return t, nil
}

// --- asking for the merge -------------------------------------------------------------------

const askTool = "ask_to_merge"

// askMerge has the main session merge the branch of a child, once it is free.
func (s *Server) askMerge(child, summary string) (string, error) {
	h := s.byID(child)
	if h == nil {
		return "", errors.New("The session is not open")
	}
	h.mu.Lock()
	t, title := &Tree{Cwd: h.s.Cwd}, h.s.Title
	h.mu.Unlock()
	if err := t.look(); err != nil {
		return "", err
	}
	switch {
	case t.Branch == "":
		return "", errors.New("No branch is checked out here: make one of this work first (git switch -c)")
	case t.Dirty:
		return "", errors.New("There are uncommitted changes in the worktree: commit them first, or remove them, then ask again")
	case t.Ahead == 0:
		return "", fmt.Errorf("The main session has everything of %s already", t.Branch)
	}
	s.trees.mu.Lock()
	_, dir := treeAt(t.Root)
	n := readTree(dir)
	n.Ask = &treeAsk{From: title, Summary: strings.TrimSpace(summary), Time: time.Now()}
	err := n.save(dir)
	s.trees.mu.Unlock()
	if err != nil {
		return "", err
	}
	main := s.mainOf(n.Main, child)
	if main == nil {
		return "The main session is not open now. It gets the request after its next answer, once the user opens it: tell them.", nil
	}
	if s.passAsks(main) {
		return "The main session was asked, and is on it now.", nil
	}
	return "The main session gets the request as soon as it is free.", nil
}

// mainOf is the open session that a child belongs to: the one it was made for, or else, as that may
// have gone on with another ID (/clear), the first one of its group.
func (s *Server) mainOf(main, child string) *Session {
	if h := s.byID(main); h != nil && main != child {
		return h
	}
	s.mu.Lock()
	all := slices.Clone(s.sessions)
	s.mu.Unlock()
	for _, h := range all {
		id, _ := h.now.Load().(string)
		if id != child && s.spaces.kin(child, id) == kinMain {
			return h
		}
	}
	return nil
}

// passAsks gives a session the requests of its children, if it is free. It is also called when a turn
// of it ended.
func (s *Server) passAsks(h *Session) (passed bool) {
	h.mu.Lock()
	cwd := h.s.Cwd
	h.mu.Unlock()
	top := projectRoot(cwd)
	if top == "" {
		return false
	}
	repo := top
	if _, in := treePath(top); in != "" {
		repo = in
	}
	dirs, _ := filepath.Glob(filepath.Join(globEscape(repo), treesIn, "*"))
	for _, root := range dirs {
		if s.passAsk(h, root) {
			passed = true // the next one's turn is when this is done
			break
		}
	}
	return passed
}

func (s *Server) passAsk(h *Session, root string) bool {
	_, dir := treeAt(root)
	if dir == "" {
		return false
	}
	s.trees.mu.Lock()
	defer s.trees.mu.Unlock()
	n := readTree(dir)
	if n.Ask == nil || s.mainOf(n.Main, s.childIn(root)) != h {
		return false
	}
	t := &Tree{Cwd: root}
	if t.look() != nil || t.Branch == "" {
		return false
	}
	if t.Ahead > 0 { // else it was merged meanwhile
		log, _ := git(root, "log", "--format=- %s", "--no-merges", "-20", "HEAD", "--not", headOf(t.MainRoot))
		if !h.handed(t.ask(n.Ask, log)) {
			return false
		}
	}
	n.Ask = nil
	n.save(dir)
	return t.Ahead > 0
}

func headOf(root string) string {
	head, err := git(root, "rev-parse", "HEAD")
	if err != nil {
		return "HEAD"
	}
	return head
}

// childIn is the ID of the session that works in a worktree.
func (s *Server) childIn(root string) string {
	s.mu.Lock()
	all := slices.Clone(s.sessions)
	s.mu.Unlock()
	for _, h := range all {
		h.mu.Lock()
		id, in := h.s.ID, inFolder(root, h.s.Cwd)
		h.mu.Unlock()
		if in {
			return id
		}
	}
	return ""
}

func globEscape(path string) string {
	return strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`).Replace(path)
}

// ask is the message that the main session gets.
func (t *Tree) ask(a *treeAsk, log string) string {
	text := "From Terminus: "
	if a.From != "" {
		text += "the child session “" + a.From + "” is done"
	} else {
		text += "a child session is done"
	}
	text += fmt.Sprintf(" and asks you to merge its branch `%s`.", t.Branch)
	if a.Summary != "" {
		text += "\n\n" + a.Summary
	}
	if log != "" {
		text += "\n\nCommits:\n" + log
	}
	return text + "\n\nCommit your own finished work first, then merge the branch. If there are conflicts, keep what both sides meant. Run the tests, " +
		"and say what was merged. If it can't be merged now, say why. Leave its worktree and branch: Terminus removes them when the child session is closed."
}

// handed gives the session a message that isn't the user's, unless it has something to do, or the user
// stopped it and may want to say something first.
func (h *Session) handed(text string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed || h.run == nil || h.starting || h.paused || h.s.Busy || h.shell != nil || len(h.s.Pending) > 0 {
		return false
	}
	return h.prompt(&Call{Do: "prompt", Prompt: &Prompt{Text: text}}) == nil
}

// treeNote tells a child, with its first message, where it works and what to do when it is done.
func (h *Session) treeNote() string {
	if h.treeTold {
		return ""
	}
	h.treeTold = true
	root, dir := treeAt(h.s.Cwd)
	if root == "" {
		return ""
	}
	n := readTree(dir)
	data, _ := json.Marshal(map[string]string{"worktree": root, "branch": branchIn(dir), "mainSessionFolder": n.Root})
	return "<child-session>From Terminus, the app this runs in, not from the user. This is a child session: the user started it beside a main " +
		"session, for a part of the work. It has its own Git worktree, on its own branch, which started at the main session's last commit. So: " +
		"change files only in this worktree, never in the main session's folder. What the main session has not committed isn't here, and neither are " +
		"files that Git ignores (installed packages, .env): install or copy what you need. Give the branch a name that says what it is for " +
		"(git branch -m). When the work is finished and tested, commit it here and call the Terminus tool " + askTool + ": the main session then merges " +
		"the branch. (Without that tool, tell the user to press Ask to Merge.) Don't merge it into another branch or push it yourself, unless the user asks. " +
		"If you need newer commits of the main session, merge its branch into yours.\n" + string(data) + "</child-session>"
}

// treeCall does the calls about worktrees.
func (s *Server) treeCall(c *Call, r *Reply) (err error) {
	switch c.Do {
	case "tree-new": // Text: the main session's folder, Key: its ID
		if !filepath.IsAbs(c.Text) || !claude.IsDir(c.Text) {
			return fmt.Errorf("There is no folder %s", c.Text)
		}
		r.Tree, err = s.makeTree(c.Text, c.Key)
	case "tree": // Text: the child's folder
		r.Tree = &Tree{Cwd: c.Text}
		err = r.Tree.look()
	case "tree-ask": // Key: the child's ID
		r.Text, err = s.askMerge(c.Key, "")
	case "tree-end":
		r.Tree, err = s.endTree(c.Text)
	}
	return err
}
