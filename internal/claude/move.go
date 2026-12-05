package claude

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// The accounts' folders were Claude Terminal's. They move to this app's own folder, and a
// link stays in the old place: paths in the accounts' files (and Claude Terminal) still work.
var oldAccountsDir = filepath.Join(DataHome(), "claude-terminal", "accounts")

// MoveAccounts moves them, unless a claude still uses them. It is called before the app
// starts any.
func MoveAccounts() {
	err := moveAccounts(oldAccountsDir, accountsDir)
	if err != nil {
		slog.Warn("the accounts stay in Claude Terminal's folder for now", "err", err)
	}
	if _, e := os.Stat(accountsDir); e != nil {
		accountsDir = oldAccountsDir // not moved
	}
}

func moveAccounts(from, to string) error {
	st, err := os.Lstat(from)
	switch {
	case err != nil || st.Mode()&os.ModeSymlink != 0:
		return nil // none, or moved already
	case exists(to):
		return errors.New(to + " is there already")
	case configUsed(from):
		return errors.New("a claude still uses one of them")
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	if err := os.Rename(from, to); err != nil {
		return err
	}
	if err := os.Symlink(to, from); err != nil {
		return err
	}
	slog.Info("moved the accounts", "from", from, "to", to)
	return nil
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// configUsed says whether a claude runs with its config in a folder.
func configUsed(dir string) bool {
	procs, _ := filepath.Glob("/proc/[0-9]*")
	for _, p := range procs {
		// Only claude: others that got the variable from a session (adb, Gradle) don't use it.
		if name, _ := os.ReadFile(filepath.Join(p, "comm")); strings.TrimSpace(string(name)) != "claude" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(p, "environ"))
		if err != nil {
			continue
		}
		for _, kv := range strings.Split(string(data), "\x00") {
			if v, ok := strings.CutPrefix(kv, "CLAUDE_CONFIG_DIR="); ok && (v == dir || strings.HasPrefix(v, dir+"/")) {
				return true
			}
		}
	}
	return false
}
