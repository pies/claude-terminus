package ui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"claude-terminus/internal/claude"
)

// Flags turn on what is still being tried: one name per line in the flags file. Unknown ones do
// nothing.
const flagSessionFilter = "todo-session-filter" // To Do: only the items about this session

var flags = sync.OnceValue(func() []string {
	data, _ := os.ReadFile(filepath.Join(claude.StateHome(), "claude-terminus", "flags"))
	return strings.Fields(string(data))
})

func flagOn(name string) bool { return slices.Contains(flags(), name) }
