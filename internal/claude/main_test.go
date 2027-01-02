package claude

import (
	"os"
	"path/filepath"
	"testing"
)

// The tests have folders of their own: what they keep must not get to the user's server and windows.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "terminus-test")
	if err != nil {
		panic(err)
	}
	for _, v := range []string{"XDG_STATE_HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME"} {
		os.Setenv(v, dir)
	}
	ProjectsDir = filepath.Join(dir, "projects")
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
