package ui

import (
	"testing"

	"terminus/internal/claude"
	"terminus/internal/server"
)

func TestHoldUp(t *testing.T) {
	o := &server.Overview{Sessions: []*server.State{
		{ID: "idle"},
		{ID: "works", Busy: true},
		{ID: "asks", Busy: true, Waiting: "Allow Bash?"},
		{ID: "shell", Shell: true},
		{ID: "back", Background: []claude.Task{{Kind: "shell"}, {Kind: "shell"}}, Agents: []claude.Agent{{}}},
	}}
	want := map[string]string{"works": "Works", "asks": "Waits for you", "shell": "Runs a command", "back": "1 agent, 2 shells run in the background"}
	all := holdUp(o)
	if len(all) != len(want) || holdUp(nil) != nil {
		t.Errorf("%d", len(all))
	}
	for _, s := range all {
		if got := holdsBy(s); got != want[s.ID] {
			t.Errorf("%s: %q", s.ID, got)
		}
	}
}
