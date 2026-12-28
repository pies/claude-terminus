package ui

import (
	"reflect"
	"testing"

	"claude-terminus/internal/todo"
)

func TestGroupThemes(t *testing.T) {
	items := todo.Parse("- Call the bakery\n- Water plants\n\n- Shop\n  - Totals\n\n- Pay rent\n\n- Home\n  - Plants\n")
	var got []string
	for _, g := range groupThemes(items) {
		name := "(loose)"
		if g.theme != nil {
			name = g.theme.Text
		}
		for _, it := range g.items {
			name += " " + it.Text
		}
		got = append(got, name)
	}
	// Loose tasks next to each other go together; one after a theme starts a group of its own.
	want := []string{"(loose) Call the bakery Water plants", "Shop Totals", "(loose) Pay rent", "Home Plants"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%q", got)
	}
	if groupThemes(nil) != nil {
		t.Error("nothing")
	}
}

func TestSmallUIHelpers(t *testing.T) {
	if plural(1, "change") != "1 change" || plural(0, "task") != "0 tasks" || plural(12, "session") != "12 sessions" {
		t.Error("plural")
	}
	if emptyText(true, true) != "Nothing found" || emptyText(false, true) != "Everything is done" ||
		emptyText(false, false) != "Nothing here yet. Terminus makes the list at the first update." {
		t.Error("emptyText")
	}
	list := []string{"Shop"}
	toggleIn(&list, "^abcd")
	toggleIn(&list, "Shop")
	if !reflect.DeepEqual(list, []string{"^abcd"}) {
		t.Errorf("toggleIn: %v", list)
	}
}

func TestRunningText(t *testing.T) {
	for _, c := range []struct {
		working int
		counts  map[string]int
		want    string
	}{
		{0, nil, ""},
		{1, nil, "Work goes on in 1 session."},
		{2, map[string]int{"agent": 1}, "Work goes on in 2 sessions. 1 agent runs in the background."},
		{0, map[string]int{"shell": 3}, "3 shells run in the background."},
		{0, map[string]int{"workflow": 1, "agent": 2, "other": 5}, "2 agents, 1 workflow run in the background."},
	} {
		if got := runningText(c.working, c.counts); got != c.want {
			t.Errorf("%d %v: %q, want %q", c.working, c.counts, got, c.want)
		}
	}
}

func TestPinnedPrompt(t *testing.T) {
	// Three prompts: 0-40, 400-440, 900-960.
	spans := []promptSpan{{0, 40, 0}, {400, 440, 380}, {900, 960, 880}}
	for top, want := range map[float64]int{
		0:    -1, // at the top: all shows
		20:   -1, // the first shows in part
		100:  0,  // the first is above
		371:  0,  // the end of its answer still shows above the second
		373:  -1, // nothing of it shows above the second
		390:  -1, // in the gap above the second
		420:  -1, // the second shows in part
		500:  1,
		1200: 2, // after the last one
	} {
		if got := pinnedPrompt(spans, top); got != want {
			t.Errorf("at %v: %d, want %d", top, got, want)
		}
	}
	// One that is no longer in the list is skipped.
	if got := pinnedPrompt([]promptSpan{{0, 40, 0}, {-1, -1, 0}}, 500); got != 0 {
		t.Errorf("%d", got)
	}
	if pinnedPrompt(nil, 100) != -1 {
		t.Error("no prompts")
	}
}
