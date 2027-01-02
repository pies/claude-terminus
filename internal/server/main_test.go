package server

import (
	"os"
	"path/filepath"
	"testing"

	"terminus/internal/claude"
)

// The tests have folders of their own: what they keep must not get to the user's server, windows and
// sessions. (A window that a test left in the real server's list opened at each of its restarts.)
func TestMain(m *testing.M) {
	if os.Getenv("TERMINUS_TEST_PORT") != "" { // TestMoveHelper, which was given its own
		os.Exit(m.Run())
	}
	dir, err := os.MkdirTemp("", "terminus-test")
	if err != nil {
		panic(err)
	}
	for _, v := range []string{"XDG_STATE_HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME"} {
		os.Setenv(v, dir)
	}
	claude.ProjectsDir = filepath.Join(dir, "projects")
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
