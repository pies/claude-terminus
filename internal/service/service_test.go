package service

import (
	"slices"
	"strings"
	"testing"
)

func TestServiceText(t *testing.T) {
	if got := text(false, `/home/a b/100%/terminus-server`, ""); !strings.Contains(got, `ExecStart="/home/a b/100%%/terminus-server" serve`) {
		t.Error(got)
	}
	if got := text(true, "/Users/a&b/x", "/log"); !strings.Contains(got, "<string>/Users/a&amp;b/x</string><string>serve</string>") {
		t.Error(got)
	}
}

func TestEnvironment(t *testing.T) {
	got := environment("HOME=/h\nSSH_AUTH_SOCK=/run/ssh=1\nCLAUDE_X=1\nCLAUDECODE=1\nODD=$'a\\nb'\n\n")
	if !slices.Equal(got, []string{"HOME=/h", "SSH_AUTH_SOCK=/run/ssh=1"}) {
		t.Errorf("%q", got)
	}
}

func TestWrite(t *testing.T) {
	if mac {
		t.Skip("another place")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	app := "/x/claude-terminus"
	if For(app) || Standalone() {
		t.Error("written before Write")
	}
	if err := Write(app); err != nil || !For(app) || For("/y/claude-terminus") || Standalone() {
		t.Errorf("the app's: %v", err)
	}
	if err := Write("/x/terminus-server"); err != nil || For(app) || !Standalone() {
		t.Errorf("terminus-server's: %v", err)
	}
}
