// Package shared reads and writes what Claude Code has of the user's own in ~/.claude, for the
// computers that have the same: CLAUDE.md, skills, hooks, agents, commands and the settings, item by
// item. The accounts of a computer have it together already (claude.PrepareAccount).
package shared

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"claude-terminus/internal/claude"
)

const (
	maxSize  = 16 << 20 // of an item; a bigger one isn't shared
	maxFiles = 2000

	Unknown = "?" // the hash of an item that can't be read, or is too big: it is left alone
)

var (
	folders = []string{"skills", "hooks", "agents", "commands", "output-styles", "rules"}
	names   = regexp.MustCompile(`^(CLAUDE\.md|settings/[A-Za-z0-9_-]+|(skills|hooks|agents|commands|output-styles|rules|marketplaces|plugins|mcp)/[^/\\\x00-\x1f]+)$`)

	// Not shared: what belongs to a login, runs a program of this computer or may hold a key. The
	// plugins and their marketplaces are installed on each computer.
	ownSettings = []string{"$schema", "env", "enabledPlugins", "extraKnownMarketplaces", "pluginConfigs", "apiKeyHelper", "awsAuthRefresh", "awsCredentialExport",
		"gcpAuthRefresh", "otelHeadersHelper", "proxyAuthHelper", "statusLine", "subagentStatusLine", "fileSuggestion", "forceLoginMethod", "forceLoginOrgUUID",
		"autoMemoryDirectory", "plansDirectory", "enabledMcpjsonServers", "disabledMcpjsonServers", "enableAllProjectMcpServers"}
	// In skills: Claude Code gets these for the account.
	ownSkills = []string{"synced"}
	skipped   = []string{".git", "node_modules", "__pycache__", ".venv", ".DS_Store"}
)

// ErrChanged: an item isn't what it was when it was read.
var ErrChanged = errors.New("It has changed meanwhile")

// File is one of an item's. Path is "" if the item is a file itself.
type File struct {
	Path string `json:"path,omitempty"`
	Run  bool   `json:"run,omitempty"` // it is a program
	Data []byte `json:"data"`
}

// Content is an item: files, or the value of a setting. Neither: it was removed.
type Content struct {
	Dir     bool            `json:"dir,omitempty"`
	Files   []File          `json:"files,omitempty"`
	Setting json.RawMessage `json:"setting,omitempty"` // with homeMark for the home folder
}

func (c *Content) none() bool { return !c.Dir && len(c.Files) == 0 && c.Setting == nil }

const homeMark = "{{home}}/"

// Store is a ~/.claude.
type Store struct {
	Dir    string
	Home   string
	Before string                      // what is replaced or removed goes here
	Run    func(words ...string) error // Claude Code's commands; nil: with the claude of this computer

	apart bool // Dir is a CLAUDE_CONFIG_DIR

	Folders func() []string // that Claude was used in; nil: not known

	repoMu  sync.Mutex
	repos   map[string]string
	reposAt time.Time

	mu   sync.Mutex
	sums map[string]sum // by path
}

type sum struct {
	size int64
	mod  time.Time
	sha  string
}

// Here is this computer's.
func Here() *Store {
	dir := claude.ConfigDir("")
	if d := os.Getenv("TERMINUS_SHARED_DIR"); d != "" { // to try it without touching one's own
		return &Store{Dir: d, apart: true, Home: claude.Home, Before: filepath.Join(d, "before")}
	}
	return &Store{Dir: dir, Folders: usedFolders, Home: claude.Home, Before: filepath.Join(claude.StateHome(), "claude-terminus", "shared-before")}
}

func own(kind, name string) bool {
	return strings.HasPrefix(name, ".") || kind == "skills" && slices.Contains(ownSkills, name) || slices.Contains(skipped, name) ||
		strings.HasSuffix(name, "~") || strings.HasSuffix(name, ".ct-tmp")
}

// Items are the hashes of what is there, by name: "skills/x", "settings/theme".
func (s *Store) Items() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]string{}
	put := func(name string, c *Content, err error) {
		if errors.Is(err, fs.ErrNotExist) {
			return
		} else if err != nil {
			out[name] = Unknown
		} else if h := c.hash(); h != "" {
			out[name] = h
		}
	}
	c, err := s.files("CLAUDE.md", false)
	put("CLAUDE.md", c, err)
	for _, kind := range folders {
		entries, _ := os.ReadDir(filepath.Join(s.Dir, kind))
		for _, e := range entries {
			name := kind + "/" + e.Name()
			if own(kind, e.Name()) || !names.MatchString(name) || kind == "skills" && e.Type().IsRegular() {
				continue
			}
			c, err := s.files(name, false)
			if errors.Is(err, fs.ErrNotExist) { // a link to what isn't there now, such as another disk
				err = errors.New("gone")
			}
			if kind == "skills" && err == nil && !c.Dir {
				continue
			}
			put(name, c, err)
		}
	}
	notes, err := s.memory()
	if err != nil {
		out["memory/"] = Unknown
	}
	for _, name := range notes {
		c, err := s.files(name, false)
		put(name, c, err)
	}
	set, err := s.settings()
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		out["settings/"] = Unknown // all of them
	}
	for _, p := range set {
		if !slices.Contains(ownSettings, p.key) && names.MatchString("settings/"+p.key) {
			put("settings/"+p.key, &Content{Setting: s.marked(p.value)}, nil)
		}
	}
	there, own, err := s.readInstalled()
	if err != nil {
		for _, kind := range installed {
			out[kind+"/"] = Unknown
		}
	}
	for name := range own {
		out[name] = Unknown
	}
	for name, v := range there {
		put(name, &Content{Setting: v}, nil)
	}
	return out
}

// hash is of what c is, "" for nothing. The files' data may be sums already.
func (c *Content) hash() string {
	if c == nil || c.none() {
		return ""
	}
	h := sha256.New()
	if c.Setting != nil {
		var v any
		d := json.NewDecoder(bytes.NewReader(c.Setting))
		d.UseNumber()
		if d.Decode(&v) != nil {
			return Unknown
		}
		data, _ := json.Marshal(v) // in one order
		h.Write(data)
	}
	fmt.Fprintln(h, c.Dir)
	for _, f := range c.Files {
		fmt.Fprintf(h, "%q %v %s\n", f.Path, f.Run, f.Data)
	}
	return hex.EncodeToString(h.Sum(nil))[:32]
}

// Hash is what Items says of an item with this content.
func (c *Content) Hash() string {
	if c == nil {
		return ""
	}
	short := *c
	short.Files = slices.Clone(c.Files)
	for i, f := range short.Files {
		short.Files[i].Data = []byte(shaOf(f.Data))
	}
	return short.hash()
}

func shaOf(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// files reads an item of files; whole: with their data, else with the sums of it. Links inside a
// folder that lead out of it are left out.
func (s *Store) files(name string, whole bool) (*Content, error) {
	at := s.at(name)
	st, err := os.Stat(at)
	if err != nil {
		return nil, err
	}
	c := &Content{Dir: st.IsDir()}
	size := int64(0)
	add := func(path, full string, st fs.FileInfo, read func() ([]byte, error)) error {
		if size += st.Size(); size > maxSize || len(c.Files) >= maxFiles {
			return errors.New("It is too big to be shared")
		}
		f := File{Path: path, Run: st.Mode()&0o100 != 0}
		if !whole {
			if had, ok := s.sums[full]; ok && had.size == st.Size() && had.mod.Equal(st.ModTime()) {
				f.Data = []byte(had.sha)
				c.Files = append(c.Files, f)
				return nil
			}
		}
		data, err := read()
		if err != nil {
			return err
		}
		if f.Data = data; !whole {
			sha := shaOf(data)
			if s.sums == nil {
				s.sums = map[string]sum{}
			}
			if time.Since(st.ModTime()) > 2*time.Second { // else it can change again at the same time
				s.sums[full] = sum{st.Size(), st.ModTime(), sha}
			}
			f.Data = []byte(sha)
		}
		c.Files = append(c.Files, f)
		return nil
	}
	if !st.IsDir() {
		if !st.Mode().IsRegular() {
			return nil, errors.New("It is no file")
		}
		return c, add("", at, st, func() ([]byte, error) { return os.ReadFile(at) })
	}
	root, err := os.OpenRoot(at)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	err = fs.WalkDir(root.FS(), ".", func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path != "." && (slices.Contains(skipped, e.Name()) || strings.HasSuffix(e.Name(), ".ct-tmp")) {
			if e.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if e.IsDir() {
			return nil
		}
		st, err := root.Stat(path)
		if err != nil || !st.Mode().IsRegular() {
			return nil
		}
		return add(path, filepath.Join(at, path), st, func() ([]byte, error) { return root.ReadFile(path) })
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(c.Files, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	return c, nil
}

func check(name string) error {
	if m := memoryItem.FindStringSubmatch(name); m != nil && !ownNote(m[1], m[2]) {
		return nil
	}
	kind, rest, _ := strings.Cut(name, "/")
	if !names.MatchString(name) || rest != "" && kind != "settings" && own(kind, rest) || kind == "settings" && slices.Contains(ownSettings, rest) {
		return fmt.Errorf("%q is not shared", name)
	}
	return nil
}

// Get reads an item. One that isn't there is an empty Content.
func (s *Store) Get(name string) (*Content, error) {
	if err := check(name); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.get(name)
}

func (s *Store) get(name string) (*Content, error) {
	if isInstalled(name) {
		items, own, err := s.readInstalled()
		if err == nil && own[name] != "" {
			err = errors.New("There is another one with this name, which is only for that computer")
		}
		return &Content{Setting: items[name]}, err
	}
	if key, ok := strings.CutPrefix(name, "settings/"); ok {
		set, err := s.settings()
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		for _, p := range set {
			if p.key == key {
				return &Content{Setting: s.marked(p.value)}, nil
			}
		}
		return &Content{}, nil
	}
	c, err := s.files(name, true)
	if errors.Is(err, fs.ErrNotExist) {
		if _, e := os.Lstat(s.at(name)); e == nil {
			return nil, errors.New("What it links to isn't there")
		}
		return &Content{}, nil
	}
	return c, err
}

// Put makes an item what c is, if its hash still is was. What was there is kept in s.Before.
func (s *Store) Put(name, was string, c *Content) error {
	if err := check(name); err != nil {
		return err
	}
	setting := strings.HasPrefix(name, "settings/") || isInstalled(name)
	if c == nil || !c.none() && setting != (c.Setting != nil) || c.Setting != nil && !json.Valid(c.Setting) ||
		!c.none() && ((name == "CLAUDE.md" || memoryItem.MatchString(name)) && c.Dir || strings.HasPrefix(name, "skills/") && !c.Dir) {
		return errors.New("This is not what the item can be")
	}
	seen := map[string]bool{}
	for _, f := range c.Files {
		if c.Dir != (f.Path != "") || c.Dir && (!filepath.IsLocal(filepath.FromSlash(f.Path)) || f.Path == ".") || seen[f.Path] {
			return fmt.Errorf("%q is no file of it", f.Path)
		}
		seen[f.Path] = true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now, err := s.get(name)
	if err != nil {
		return err
	}
	if now.Hash() != was {
		return ErrChanged
	}
	if now.Hash() == c.Hash() {
		return nil
	}
	if err := s.keep(name, now); err != nil {
		return fmt.Errorf("What was there could not be kept: %w", err)
	}
	if isInstalled(name) {
		return s.install(name, c.Setting, now)
	}
	if setting {
		return s.set(strings.TrimPrefix(name, "settings/"), c.Setting)
	}
	at := s.at(name)
	if c.none() || !now.none() && now.Dir != c.Dir {
		if err := s.remove(name, at, now); err != nil || c.none() {
			return err
		}
	}
	if !c.Dir {
		return write(at, c.Files[0])
	}
	if err := os.MkdirAll(at, 0o755); err != nil {
		return err
	}
	root, err := os.OpenRoot(at) // nothing is written outside it, whatever links it has
	if err != nil {
		return err
	}
	defer root.Close()
	for _, f := range c.Files {
		if dir := filepath.Dir(f.Path); dir != "." {
			if err := root.MkdirAll(dir, 0o755); err != nil {
				return err
			}
		}
		if old := slices.IndexFunc(now.Files, func(o File) bool { return o.Path == f.Path }); old >= 0 && now.Files[old].Run == f.Run && bytes.Equal(now.Files[old].Data, f.Data) {
			continue
		}
		tmp := f.Path + ".ct-tmp"
		if err := root.WriteFile(tmp, f.Data, mode(f)); err != nil {
			return err
		}
		if err := root.Rename(tmp, f.Path); err != nil {
			return err
		}
	}
	for _, f := range now.Files {
		if now.Dir && !seen[f.Path] {
			if err := root.Remove(f.Path); err != nil {
				return err
			}
			for dir := filepath.Dir(f.Path); dir != "." && root.Remove(dir) == nil; dir = filepath.Dir(dir) { // empty now
			}
		}
	}
	return nil
}

func mode(f File) os.FileMode {
	if f.Run {
		return 0o755
	}
	return 0o644
}

// write replaces a file, also one that is a link: what it links to.
func write(at string, f File) error {
	if to, err := filepath.EvalSymlinks(at); err == nil {
		at = to
	}
	return claude.WriteFile(at, f.Data, mode(f))
}

// remove takes an item away. Of a link, only the link: what it leads to can be somebody's project.
func (s *Store) remove(name, at string, now *Content) error {
	st, err := os.Lstat(at)
	if err != nil {
		return err
	}
	if !st.IsDir() {
		return os.Remove(at)
	}
	to := filepath.Join(s.Before, stamp()+"-removed", filepath.FromSlash(name)) // with what isn't shared of it
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	return os.Rename(at, to)
}

func stamp() string { return time.Now().Format("20060102-150405.000") }

func (s *Store) keep(name string, c *Content) error {
	if c.none() {
		return nil
	}
	at := filepath.Join(s.Before, stamp(), filepath.FromSlash(name))
	if err := os.MkdirAll(s.Before, 0o700); err != nil {
		return err
	}
	if c.Setting != nil {
		return claude.WriteFile(at+".json", append(s.unmarked(c.Setting), '\n'), 0o600)
	}
	for _, f := range c.Files {
		if err := claude.WriteFile(filepath.Join(at, filepath.FromSlash(f.Path)), f.Data, mode(f)); err != nil {
			return err
		}
	}
	return nil
}

// --- settings.json --------------------------------------------------------------------------

type pair struct {
	key   string
	value json.RawMessage
}

func (s *Store) settingsFile() string { return filepath.Join(s.Dir, "settings.json") }

// settings are in the order of the file, which stays when one is changed.
func (s *Store) settings() (out []pair, err error) {
	data, err := os.ReadFile(s.settingsFile())
	if err != nil {
		return nil, err
	}
	if !json.Valid(data) {
		return nil, errors.New("settings.json is broken")
	}
	d := json.NewDecoder(bytes.NewReader(data))
	if t, _ := d.Token(); t != json.Delim('{') {
		return nil, errors.New("settings.json is broken")
	}
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return nil, err
		}
		p := pair{key: key.(string)}
		if err := d.Decode(&p.value); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

// set changes one, or removes it.
func (s *Store) set(key string, value json.RawMessage) error {
	all, err := s.settings()
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	i := slices.IndexFunc(all, func(p pair) bool { return p.key == key })
	switch {
	case value == nil && i >= 0:
		all = slices.Delete(all, i, i+1)
	case value == nil:
		return nil
	case i >= 0:
		all[i].value = s.unmarked(value)
	default:
		all = append(all, pair{key, s.unmarked(value)})
	}
	var b bytes.Buffer
	b.WriteString("{")
	for i, p := range all {
		if i > 0 {
			b.WriteString(",")
		}
		name, _ := json.Marshal(p.key)
		b.Write(append(append([]byte("\n  "), name...), ": "...))
		if err := json.Indent(&b, bytes.TrimSpace(p.value), "  ", "  "); err != nil {
			return err
		}
	}
	b.WriteString("\n}\n")
	perm := os.FileMode(0o600)
	if st, err := os.Stat(s.settingsFile()); err == nil {
		perm = st.Mode().Perm()
	}
	at := s.settingsFile()
	if to, err := filepath.EvalSymlinks(at); err == nil {
		at = to
	}
	return claude.WriteFile(at, b.Bytes(), perm)
}

// marked is a setting without this computer's home folder, which has another name elsewhere.
func (s *Store) marked(v json.RawMessage) json.RawMessage {
	return bytes.ReplaceAll(v, []byte(s.Home+"/"), []byte(homeMark))
}

func (s *Store) unmarked(v json.RawMessage) json.RawMessage {
	return bytes.ReplaceAll(v, []byte(homeMark), []byte(s.Home+"/"))
}
