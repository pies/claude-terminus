package todo

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestShared(t *testing.T) {
	items := Parse(`- Shop
  - fix totals - ABC-12
  - shop MR open - https://gitlab.com/x/shop/-/merge_requests/7
- Garden
  - water the cart-tools beds
  - plan beds - ABC-99
`)
	got := Shared(items, "Looking at ABC-12, then https://gitlab.com/x/shop/-/merge_requests/7/diffs", "/w/shop")
	want := []string{"fix totals - abc-12", "shop", "shop mr open - https://gitlab.com/x/shop/-/merge_requests/7"}
	if keys := slices.Sorted(maps.Keys(got)); !slices.Equal(keys, want) {
		t.Errorf("%v, not %v", keys, want)
	}
	if got := Shared(items, "", "/w/cart"); len(got) != 0 {
		t.Errorf("a folder inside a word: %v", got)
	}
}

func TestTakeSources(t *testing.T) {
	s := State{Sources: map[string][]string{"old one": {"aaaaaaaa"}, "gone": {"bbbbbbbb"}}}
	s.takeSources("fix totals - ABC-12 | 1234abcd 5678ef90\n- Old one | 1234abcd\nnot an item | 1234abcd\nnonsense", "- Shop\n  - fix totals - ABC-12\n  - old one\n")
	want := map[string][]string{"fix totals - abc-12": {"1234abcd", "5678ef90"}, "old one": {"aaaaaaaa", "1234abcd"}}
	if !maps.EqualFunc(s.Sources, want, slices.Equal) {
		t.Errorf("%v, not %v", s.Sources, want)
	}
	c := &Compiler{State: s}
	if got := c.FromSources("1234abcd-0000"); len(got) != 2 {
		t.Errorf("from sources: %v", got)
	}
}

func TestPromptSources(t *testing.T) {
	c := &Compiler{Config: &Config{}}
	if p := c.prompt(); strings.Contains(p, "<sources>") || !strings.Contains(p, "exactly five parts") {
		t.Error("sources asked for without the flag")
	}
	c.Sources = true
	if p := c.prompt(); !strings.Contains(p, "<sources>") || !strings.Contains(p, "exactly six parts") {
		t.Error("sources not asked for")
	}
}

func TestStamp(t *testing.T) {
	var s State
	day := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	if !s.Stamp(Parse("- A\n  - b\n"), day) || len(s.Seen) != 2 {
		t.Fatalf("first: %v", s.Seen)
	}
	if s.Stamp(Parse("- A\n  - b\n"), day.Add(time.Hour)) {
		t.Error("nothing new, yet changed")
	}
	s.Stamp(Parse("- A\n  - c\n"), day.Add(time.Hour))
	if s.Seen["a"] != stamp(day) || s.Seen["c"] != stamp(day.Add(time.Hour)) || len(s.Seen) != 2 {
		t.Errorf("then: %v", s.Seen)
	}
}

func TestSplit(t *testing.T) {
	for in, want := range map[string][2]string{
		"watch the fares import | on prod since 9 Dec - ABC-1": {"watch the fares import", "on prod since 9 Dec - ABC-1"},
		"just a title - ABC-2":                                 {"just a title - ABC-2", ""},
		"a | b | c":                                            {"a", "b | c"},
	} {
		if title, details := Split(in); title != want[0] || details != want[1] {
			t.Errorf("%q: %q %q", in, title, details)
		}
	}
	got := sortThemes("- Waiting\n  - x\n\n- Releases | many\n  - y\n", "Releases | most urgent\nWaiting | blocked")
	if !strings.HasPrefix(got, "- Releases") {
		t.Errorf("a theme with details isn't sorted: %q", got)
	}
}
