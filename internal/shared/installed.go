package shared

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"claude-terminus/internal/claude"
)

// Plugins, their marketplaces and the MCP servers are items too, but only by name and address: each
// computer gets and keeps its own, with Claude Code's commands. Keys never go over: an MCP server that
// has some is without them on another computer, until they are set there.

var (
	pluginID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*@[A-Za-z0-9][A-Za-z0-9._-]*$`)
	repoName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*/[A-Za-z0-9][A-Za-z0-9._-]*$`)
	gitURL   = regexp.MustCompile(`^(https://|ssh://|git@)[A-Za-z0-9][^\s]*$`)
	mcpName  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)
	program  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	secret   = regexp.MustCompile(`(?i)key|token|secret|passw|bearer|auth`)
)

var installed = []string{"marketplaces", "plugins", "mcp"} // in the order they are needed

func isInstalled(name string) bool {
	kind, _, ok := strings.Cut(name, "/")
	return ok && slices.Contains(installed, kind)
}

type source struct {
	Source string `json:"source"`
	Repo   string `json:"repo,omitempty"`
	URL    string `json:"url,omitempty"`
}

// address is what "claude plugin marketplace add" takes, "" if the source can't be had elsewhere.
func (s source) address() string {
	switch {
	case s.Source == "github" && repoName.MatchString(s.Repo):
		return s.Repo
	case s.Source == "git" && gitURL.MatchString(s.URL):
		if u, err := url.Parse(s.URL); err == nil && u.User != nil && u.Scheme == "https" { // a key
			return ""
		}
		return s.URL
	}
	return ""
}

type plugin struct {
	On bool `json:"on"`
}

type mcpServer struct {
	Type    string   `json:"type,omitempty"`
	URL     string   `json:"url,omitempty"`
	Command string   `json:"command,omitempty"`
	Args    []string `json:"args,omitempty"`
}

// readInstalled gives what is there and can be shared, and why the rest can't.
func (s *Store) readInstalled() (items map[string]json.RawMessage, own map[string]string, err error) {
	items, own = map[string]json.RawMessage{}, map[string]string{}
	put := func(name string, v any) { items[name], _ = json.Marshal(v) }
	read := func(path string, v any) error {
		data, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		} else if err != nil {
			return err
		}
		return json.Unmarshal(data, v)
	}

	markets := map[string]struct {
		Source json.RawMessage `json:"source"`
	}{}
	if err := read(filepath.Join(s.Dir, "plugins", "known_marketplaces.json"), &markets); err != nil {
		return nil, nil, err
	}
	for name, m := range markets {
		var src source
		json.Unmarshal(m.Source, &src)
		plain, _ := json.Marshal(src)
		switch same := (&Content{Setting: plain}).hash() == (&Content{Setting: m.Source}).hash(); {
		case !mcpName.MatchString(strings.ReplaceAll(name, ".", "-")):
		case src.address() == "" || !same: // such as one with a branch
			own["marketplaces/"+name] = "It is not a plain repository, but for example a folder of one computer"
		default:
			put("marketplaces/"+name, src)
		}
	}

	var list struct {
		Plugins map[string][]struct {
			Scope string `json:"scope"`
		} `json:"plugins"`
	}
	var set struct {
		Enabled map[string]any `json:"enabledPlugins"`
	}
	if err := read(filepath.Join(s.Dir, "plugins", "installed_plugins.json"), &list); err != nil {
		return nil, nil, err
	}
	if err := read(s.settingsFile(), &set); err != nil {
		return nil, nil, err
	}
	for id, where := range list.Plugins {
		_, market, _ := strings.Cut(id, "@")
		user := false
		for _, w := range where {
			user = user || w.Scope == "user"
		}
		if !user || !pluginID.MatchString(id) {
			continue // a project's: that brings it along
		}
		if items["marketplaces/"+market] == nil {
			own["plugins/"+id] = "Its marketplace is not shared"
			continue
		}
		put("plugins/"+id, plugin{set.Enabled[id] == true})
	}

	servers, err := s.mcpServers()
	if err != nil {
		return nil, nil, err
	}
	for name, raw := range servers {
		m, why := portable(raw)
		if !mcpName.MatchString(name) {
			why = "Its name can't be used"
		}
		if why != "" {
			own["mcp/"+name] = why
			continue
		}
		put("mcp/"+name, m)
	}
	return items, own, nil
}

func (s *Store) claudeFile() string {
	if s.apart {
		return filepath.Join(s.Dir, ".claude.json")
	}
	return s.Dir + ".json"
}

func (s *Store) mcpServers() (map[string]json.RawMessage, error) {
	var file struct {
		Servers map[string]json.RawMessage `json:"mcpServers"`
	}
	data, err := os.ReadFile(s.claudeFile())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	return file.Servers, json.Unmarshal(data, &file)
}

// portable is an MCP server without its keys, or why it is only for this computer.
func portable(raw json.RawMessage) (m mcpServer, why string) {
	if json.Unmarshal(raw, &m) != nil {
		return m, "It can't be read"
	}
	if m.URL != "" {
		m.Command, m.Args = "", nil
		u, err := url.Parse(m.URL)
		if err != nil || u.Scheme != "https" && u.Scheme != "http" {
			return m, "Its address can't be read"
		}
		host := u.Hostname()
		if host == "localhost" || strings.HasPrefix(host, "127.") || host == "::1" {
			return m, "It runs on one computer"
		}
		if u.User != nil || secret.MatchString(u.RawQuery) {
			return m, "Its address has a key"
		}
		return m, ""
	}
	if !program.MatchString(m.Command) {
		return m, "It is a program of one computer"
	}
	for _, a := range m.Args {
		if secret.MatchString(a) {
			return m, "It is started with a key"
		}
		if strings.HasPrefix(a, "/") || strings.HasPrefix(a, "~") || strings.HasPrefix(a, ".") || strings.Contains(a, "=/") {
			return m, "It uses files of one computer"
		}
	}
	if m.Type == "" {
		m.Type = "stdio"
	}
	return m, ""
}

// Own is what stays this computer's, and why.
func (s *Store) Own() map[string]string {
	out := map[string]string{}
	for name, h := range s.Items() {
		if h == Unknown && !strings.HasSuffix(name, "/") {
			out[name] = "It can't be read, or is too big"
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, own, _ := s.readInstalled()
	maps.Copy(out, own)
	set, _ := s.settings()
	for _, p := range set {
		if slices.Contains(ownSettings, p.key) && !slices.Contains([]string{"$schema", "enabledPlugins", "extraKnownMarketplaces"}, p.key) {
			out["settings/"+p.key] = "It can hold keys, or names what only one computer has"
		}
	}
	return out
}

// install makes a plugin, marketplace or MCP server what value says; nil: it is removed.
func (s *Store) install(name string, value json.RawMessage, now *Content) error {
	kind, id, _ := strings.Cut(name, "/")
	strict := func(v any) error {
		d := json.NewDecoder(bytes.NewReader(value))
		d.DisallowUnknownFields()
		return d.Decode(v)
	}
	run := s.Run
	if run == nil {
		run = s.runClaude
	}
	switch kind {
	case "marketplaces":
		if value == nil {
			return run("plugin", "marketplace", "remove", id)
		}
		var src source
		if err := strict(&src); err != nil || src.address() == "" {
			return errors.New("This is no marketplace")
		}
		if !now.none() {
			if err := run("plugin", "marketplace", "remove", id); err != nil {
				return err
			}
		}
		return run("plugin", "marketplace", "add", "--scope", "user", src.address())
	case "plugins":
		if !pluginID.MatchString(id) {
			return errors.New("This is no plugin")
		}
		if value == nil {
			return run("plugin", "uninstall", "--scope", "user", id)
		}
		var p plugin
		if err := strict(&p); err != nil {
			return errors.New("This is no plugin")
		}
		if now.none() {
			if err := run("plugin", "install", "--scope", "user", id); err != nil || p.On {
				return err
			}
		}
		if p.On {
			return run("plugin", "enable", "--scope", "user", id)
		}
		return run("plugin", "disable", "--scope", "user", id)
	}
	// An MCP server.
	if value == nil {
		return run("mcp", "remove", "--scope", "user", id)
	}
	var m mcpServer
	if err := strict(&m); err != nil {
		return errors.New("This is no MCP server")
	}
	if _, why := portable(value); why != "" {
		return errors.New("This MCP server is only for another computer")
	}
	servers, err := s.mcpServers()
	if err != nil {
		return err
	}
	all := map[string]json.RawMessage{}
	json.Unmarshal(value, &all)
	old := servers[id]
	if old != nil { // its keys stay
		had := map[string]json.RawMessage{}
		json.Unmarshal(old, &had)
		for key, v := range had {
			if all[key] == nil && !slices.Contains([]string{"type", "url", "command", "args"}, key) {
				all[key] = v
			}
		}
		if err := run("mcp", "remove", "--scope", "user", id); err != nil {
			return err
		}
	}
	data, _ := json.Marshal(all)
	err = run("mcp", "add-json", "--scope", "user", id, string(data))
	if err != nil && old != nil {
		run("mcp", "add-json", "--scope", "user", id, string(old))
	}
	return err
}

const patience = 3 * time.Minute // a marketplace is a repository to clone

func (s *Store) runClaude(words ...string) error {
	line := "exec claude"
	for _, w := range words {
		line += " " + claude.ShellQuote(w)
	}
	cmd := exec.Command(claude.Shell(), "-lc", line)
	cmd.Dir = claude.Home
	cmd.Env = slices.DeleteFunc(os.Environ(), func(e string) bool { return strings.HasPrefix(e, "CLAUDE") })
	cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0")
	if s.apart {
		cmd.Env = append(cmd.Env, "CLAUDE_CONFIG_DIR="+s.Dir)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // git has no terminal to ask on
	cmd.WaitDelay = time.Second
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		return err
	}
	timer := time.AfterFunc(patience, func() { syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) })
	defer timer.Stop()
	if err := cmd.Wait(); err != nil {
		text := strings.Join(strings.Fields(out.String()), " ")
		if r := []rune(text); len(r) > 200 {
			text = "…" + string(r[len(r)-200:])
		}
		return fmt.Errorf("claude %s: %s", words[0], strings.TrimSpace(text))
	}
	return nil
}
