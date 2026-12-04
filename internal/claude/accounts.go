package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Accounts: a project's tabs can log in to Claude with another account.
//
// The main account is ~/.claude (with ~/.claude.json). Another account is a folder that claude
// uses as CLAUDE_CONFIG_DIR, with its own login and account file; everything else (settings,
// CLAUDE.md, skills, plugins, memory, sessions) is a link to the same thing in ~/.claude. The
// folders are Claude Terminal's, so an account made in either app is there in both.

var (
	mainDir     = filepath.Join(Home, ".claude")
	mainFile    = filepath.Join(Home, ".claude.json")
	ProjectsDir = filepath.Join(mainDir, "projects")
	accountsDir = filepath.Join(DataHome(), "claude-terminal", "accounts")
)

func xdg(name, fallback string) string {
	if d := os.Getenv(name); d != "" {
		return d
	}
	return filepath.Join(Home, fallback)
}

func DataHome() string   { return xdg("XDG_DATA_HOME", ".local/share") }
func StateHome() string  { return xdg("XDG_STATE_HOME", ".local/state") }
func ConfigHome() string { return xdg("XDG_CONFIG_HOME", ".config") }
func CacheHome() string  { return xdg("XDG_CACHE_HOME", ".cache") }

// What of ~/.claude belongs to one account.
var (
	ownFiles = []string{".credentials.json", "backups", "daemon", "daemon.log", "daemon-auth-status.json",
		"daemon-auth-cooldown", "daemon.status.json", "bridge-spawn", "jobs", "stats-cache.json"}
	ownPrefixes = []string{".claude.json", "policy-limits", "remote-settings"}
)

func own(name string) bool {
	return slices.Contains(ownFiles, name) ||
		slices.ContainsFunc(ownPrefixes, func(p string) bool { return strings.HasPrefix(name, p) })
}

// passing files (locks, temporary ones) come and go while claude writes. A link to a lock
// outlives it and looks like a lock held for good.
func passing(name string) bool {
	return strings.HasSuffix(name, ".lock") || strings.HasSuffix(name, ".ct-tmp") ||
		strings.Contains(name, ".tmp.") || strings.HasSuffix(name, ".tmp")
}

// Accounts are the names of the accounts besides the main one.
func Accounts() []string {
	entries, _ := os.ReadDir(accountsDir)
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	return out
}

// ConfigDir is an account's folder; "" is the main account.
func ConfigDir(account string) string {
	if account == "" {
		return mainDir
	}
	return filepath.Join(accountsDir, account)
}

func accountFile(account string) string {
	if account == "" {
		return mainFile
	}
	return filepath.Join(ConfigDir(account), ".claude.json")
}

func credentialsFile(account string) string {
	return filepath.Join(ConfigDir(account), ".credentials.json")
}

// LoggedIn says whether the account has a login.
func LoggedIn(account string) bool {
	_, err := os.Stat(credentialsFile(account))
	return err == nil
}

// ReadJSON fills v from a file; false if it can't be read.
func ReadJSON(path string, v any) bool {
	data, err := os.ReadFile(path)
	return err == nil && decode(data, v) == nil
}

// WriteFile replaces a file at once, so that nobody reads half of it.
func WriteFile(path string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".ct-tmp"
	if err := os.WriteFile(tmp, data, perm); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// AccountLabel is "Private (me@example.com)".
func AccountLabel(account string) string {
	name := account
	if name == "" {
		name = "Main"
	}
	var f struct {
		Account struct {
			Email string `json:"emailAddress"`
		} `json:"oauthAccount"`
	}
	ReadJSON(accountFile(account), &f)
	if f.Account.Email != "" {
		return name + " (" + f.Account.Email + ")"
	}
	if account != "" {
		return name + " (not logged in yet)"
	}
	return name
}

func ValidAccount(name string) bool {
	return name != "" && !strings.Contains(name, "/") && !strings.HasPrefix(name, ".")
}

// CreateAccount makes an account's folder. Folder trust and per-project choices carry over,
// the login does not.
func CreateAccount(name string) error {
	if _, err := os.Stat(accountFile(name)); err != nil {
		main, kept := map[string]json.RawMessage{}, map[string]json.RawMessage{}
		ReadJSON(mainFile, &main)
		for _, k := range []string{"projects", "mcpServers"} {
			if v, ok := main[k]; ok {
				kept[k] = v
			}
		}
		data, _ := json.MarshalIndent(kept, "", "  ")
		if err := WriteFile(accountFile(name), data, 0o600); err != nil {
			return err
		}
	}
	PrepareAccount(name)
	return nil
}

// PrepareAccount links what is shared and copies the user's MCP servers, before a tab starts
// with this account.
func PrepareAccount(name string) {
	if name == "" {
		return
	}
	dir := ConfigDir(name)
	os.MkdirAll(dir, 0o755)
	entries, _ := os.ReadDir(mainDir)
	for _, e := range entries {
		if own(e.Name()) || passing(e.Name()) {
			continue
		}
		dst := filepath.Join(dir, e.Name())
		if _, err := os.Lstat(dst); err != nil {
			os.Symlink(filepath.Join(mainDir, e.Name()), dst)
		}
	}
	main, mine := map[string]json.RawMessage{}, map[string]json.RawMessage{}
	ReadJSON(mainFile, &main)
	if !ReadJSON(accountFile(name), &mine) && fileExists(accountFile(name)) {
		return // being written: leave it alone
	}
	var a, b any
	json.Unmarshal(main["mcpServers"], &a)
	json.Unmarshal(mine["mcpServers"], &b)
	if a != nil && !equalJSON(a, b) {
		mine["mcpServers"] = main["mcpServers"]
		if data, err := json.MarshalIndent(mine, "", "  "); err == nil {
			WriteFile(accountFile(name), data, 0o600)
		}
	}
}

func equalJSON(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// IsDir says whether a folder is there.
func IsDir(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

// AccountEnv is what a claude of this account gets in its environment.
func AccountEnv(account string) []string {
	if account == "" {
		return nil
	}
	return []string{"CLAUDE_CONFIG_DIR=" + ConfigDir(account)}
}

// RespondsToShell is Claude Code's setting: whether Claude answers after a ! command.
func RespondsToShell(account string) bool {
	var f struct {
		Respond *bool `json:"respondToBashCommands"`
	}
	ReadJSON(filepath.Join(ConfigDir(account), "settings.json"), &f)
	return f.Respond == nil || *f.Respond
}
