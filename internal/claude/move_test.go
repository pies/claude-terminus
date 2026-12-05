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

func TestConfigUsed(t *testing.T) {
	if configUsed(t.TempDir()) {
		t.Error("nothing uses a new folder")
	}
}
