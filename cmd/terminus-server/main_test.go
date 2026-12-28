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

func TestCommands(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir()) // no server there
	var out bytes.Buffer
	for _, words := range []string{"nonsense", "pair now", "remove", "remove phone", "pair", "status", "add", "add x", "computers", "forget x", "join", "allow", "allow x", "use", "use x", "use x work", "token", "login", "login x", "login x mine"} {
		if err := run(strings.Fields(words), &out); err == nil {
			t.Errorf("%s: no error", words)
		}
	}
	if err := run([]string{"devices"}, &out); err != nil || !strings.Contains(out.String(), "No device") {
		t.Errorf("%v %s", err, out.String())
	}
}
