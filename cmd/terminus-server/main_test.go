package main

import (
	"bytes"
	"strings"
	"testing"

	"claude-terminus/internal/server"
)

func TestNamed(t *testing.T) {
	all := []server.Device{{ID: "a1", Name: "Phone"}, {ID: "b2", Name: "Laptop"}, {ID: "c3", Name: "laptop"}}
	for name, want := range map[string]string{"phone": "a1", "c3": "c3", "laptop": "", "tablet": "", "": ""} {
		if d, err := named(all, name); (err == nil) != (want != "") || err == nil && d.ID != want {
			t.Errorf("%q: %v %v", name, d, err)
		}
	}
}

func TestServiceText(t *testing.T) {
	if got := serviceText(false, `/home/a b/100%/terminus-server`, ""); !strings.Contains(got, `ExecStart="/home/a b/100%%/terminus-server" serve`) {
		t.Error(got)
	}
	if got := serviceText(true, "/Users/a&b/x", "/log"); !strings.Contains(got, "<string>/Users/a&amp;b/x</string><string>serve</string>") {
		t.Error(got)
	}
}

func TestCommands(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir()) // no server there
	var out bytes.Buffer
	for _, words := range []string{"nonsense", "pair now", "remove", "remove phone", "pair", "status", "add", "add x", "computers", "forget x"} {
		if err := run(strings.Fields(words), &out); err == nil {
			t.Errorf("%s: no error", words)
		}
	}
	if err := run([]string{"devices"}, &out); err != nil || !strings.Contains(out.String(), "No device") {
		t.Errorf("%v %s", err, out.String())
	}
}
