package ui

import (
	"os"
	"testing"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
)

// Enter while the history is still being read: the prompt stays, and goes once Claude runs.
func TestEnterWhileLoading(t *testing.T) {
	if os.Getenv("TERMINUS_LEAKS") == "" {
		t.Skip("set TERMINUS_LEAKS=1 to run it; it needs a display")
	}
	adw.Init()
	c := NewConversation("loading", t.TempDir(), "", "", true)
	c.loading = true
	c.setPrompt("Hello there", true)
	c.submit()
	if c.first != "Hello there" || c.entry.text() != "Hello there" {
		t.Errorf("first %q, prompt %q", c.first, c.entry.text())
	}
}
