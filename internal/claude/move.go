package claude

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// The app was called Claude Terminus until 2.0, and so were its folders. They get the new name, and
// a link stays in the old place: what still runs, and an older version, find everything there.
const oldName, newName = "claude-terminus", "terminus"

// MoveFolders is called before anything reads or writes them, by the app and by its server.
func MoveFolders() {
	for _, home := range []string{StateHome(), ConfigHome(), CacheHome()} {
		if err := moveFolder(filepath.Join(home, oldName), filepath.Join(home, newName)); err != nil {
			slog.Warn("a folder keeps its old name for now", "err", err)
		}
	}
	// The accounts are there. On a Mac, Claude finds an account's login by the folder's path.
	from, to := filepath.Join(DataHome(), oldName), filepath.Join(DataHome(), newName)
	if runtime.GOOS != "darwin" && !configUsed(filepath.Join(from, "accounts")) {
		if err := moveFolder(from, to); err != nil {
			slog.Warn("the accounts' folder keeps its old name for now", "err", err)
		}
	}
	if old := filepath.Join(from, "accounts"); !exists(accountsDir) && exists(old) {
		accountsDir = old // not moved
	}
}

// removeEmpty removes a folder that has nothing but empty folders in it.
func removeEmpty(dir string) bool {
	all, _ := os.ReadDir(dir)
	for _, e := range all {
		if !e.IsDir() || !removeEmpty(filepath.Join(dir, e.Name())) {
			return false
		}
	}
	return os.Remove(dir) == nil
}

func moveFolder(from, to string) error {
	st, err := os.Lstat(from)
	switch {
	case err != nil || !st.IsDir():
		return nil // none, or moved already
	case exists(to) && !removeEmpty(to):
		return errors.New(to + " is there already")
	}
	if err := os.Rename(from, to); err != nil {
		if exists(to) {
			return nil // the app and the server start at the same time: the other one did it
		}
		return err
	}
	if err := os.Symlink(to, from); err != nil && !exists(from) {
		return errors.Join(err, os.Rename(to, from)) // without the link, what runs would lose it
	}
	slog.Info("a folder has a new name", "from", from, "to", to)
	return nil
}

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
