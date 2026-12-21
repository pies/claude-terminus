package ui

import (
	"slices"
	"testing"

	"claude-terminus/internal/todo"
)

func TestTaskPlace(t *testing.T) {
	items := todo.Parse("- Shop ^sh01\n  - Launch: ^la01\n    - Fix the total | in review - ABC-12 ^ab01\n      - Write a test ^st01\n  - Flour ^fl01\n- Call home ^ca01\n")
	for _, c := range []struct{ id, path, theme, title, details string }{
		{"ab01", "Shop: Launch", "Shop › Launch", "Fix the total", "in review"},
		{"st01", "Shop: Launch: Fix the total | in review - ABC-12", "Shop › Launch › Fix the total", "Write a test", ""},
		{"fl01", "Shop", "Shop", "Flour", ""},
		{"ca01", "", "", "Call home", ""},
		{"la01", "Shop", "Shop", "Launch", "1 open task"},
		{"sh01", "", "", "Shop", "2 open tasks"},
	} {
		at := findPlaceOf(items, c.id)
		if at.it == nil {
			t.Fatalf("%s: not found", c.id)
		}
		theme, title, details := at.texts()
		if at.path != c.path || theme != c.theme || title != c.title || details != c.details {
			t.Errorf("%s: %q, %q %q %q", c.id, at.path, theme, title, details)
		}
	}
	if findPlaceOf(items, "").it != nil || findPlaceOf(items, "none").it != nil {
		t.Error("found what isn't there")
	}
	// Only what the task is in unfolds.
	got := findPlaceOf(items, "st01").unfold([]string{"Shop", "Home", "^la01", "^ab01", "^fl01", "next:later"})
	if want := []string{"Home", "^fl01", "next:later"}; !slices.Equal(got, want) {
		t.Errorf("unfolded: %q", got)
	}
}
