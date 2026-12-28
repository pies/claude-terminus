package claude

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMoveAccounts(t *testing.T) {
	d := t.TempDir()
	from, to := filepath.Join(d, "old", "accounts"), filepath.Join(d, "new", "accounts")
	os.MkdirAll(filepath.Join(from, "Private"), 0o700)
	os.WriteFile(filepath.Join(from, "Private", ".claude.json"), []byte("{}"), 0o600)
	if err := moveAccounts(from, to); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(to, "Private", ".claude.json")); err != nil {
		t.Error("not moved:", err)
	}
	if _, err := os.Stat(filepath.Join(from, "Private", ".claude.json")); err != nil {
		t.Error("the old path does not lead there:", err)
	}
	if err := moveAccounts(from, to); err != nil {
		t.Error("once more:", err)
	}
}

func TestMoveFolders(t *testing.T) {
	d := t.TempDir()
	from, to := filepath.Join(d, oldName), filepath.Join(d, newName)
	if err := moveFolder(from, to); err != nil || exists(to) {
		t.Error("nothing to move:", err)
	}
	os.MkdirAll(from, 0o700)
	kept, _ := os.Create(filepath.Join(from, "log")) // by a program that still runs
	defer kept.Close()
	for range 2 { // the second time there is nothing to do
		if err := moveFolder(from, to); err != nil {
			t.Fatal(err)
		}
	}
	kept.WriteString("a")
	os.WriteFile(filepath.Join(from, "state"), []byte("b"), 0o600)
	for name, want := range map[string]string{"log": "a", "state": "b"} {
		if got, _ := os.ReadFile(filepath.Join(to, name)); string(got) != want {
			t.Errorf("%s has %q", name, got)
		}
	}
	// Both are there: only one that has no file in it gives way.
	from, to = filepath.Join(d, "x", oldName), filepath.Join(d, "x", newName)
	os.MkdirAll(from, 0o700)
	os.MkdirAll(filepath.Join(to, "todo", "a"), 0o700)
	os.WriteFile(filepath.Join(to, "todo", "b"), nil, 0o600)
	if moveFolder(from, to) == nil {
		t.Error("moved over another folder")
	}
	os.Remove(filepath.Join(to, "todo", "b"))
	if err := moveFolder(from, to); err != nil {
		t.Error("empty folders are in the way:", err)
	}
}

func TestConfigUsed(t *testing.T) {
	if configUsed(t.TempDir()) {
		t.Error("nothing uses a new folder")
	}
}
