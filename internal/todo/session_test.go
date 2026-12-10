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

func TestEdits(t *testing.T) {
	if got := numbered(sample); !strings.HasPrefix(got, "L1 - Releases - this week\nL2   - shop 1.2") || !strings.Contains(got, "\nL6 - Ideas\n") {
		t.Errorf("numbered: %q", got)
	}
	got, err := applyEdits(sample, `L2 = - shop 1.2 to production | waits for the tester - ABC-1
L4 x
L7 + - dark mode | in the settings
L7 +   - a toggle
L9 x
L0 + - Waiting
L0 +   - a reply
L9 + - Hardware
L9 +   - a cable

none`)
	want := "- Waiting\n  - a reply\n\n- Releases - this week\n  - shop 1.2 to production | waits for the tester - ABC-1\n    + stage\n\n" +
		"- Ideas\n  - dark mode\n\n- dark mode | in the settings\n  - a toggle\n\n- Hardware\n  - a cable\n"
	if err != nil || got != want {
		t.Errorf("%v\n%s", err, got)
	}
	for _, bad := range []string{"L99 x", "L0 = - x", "change line 2", "L2 ? x"} {
		if _, err := applyEdits(sample, bad); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

func TestTitles(t *testing.T) {
	text := "- Releases\n  - Hex 1.57.2 is on prod (live 10:16 UTC 9 Dec, replaced hotfix 1.56.17); first fares import fine - ABC-7 https://gitlab.com/x/hex/-/merge_requests/3\n" +
		"    + a short done one\n  - short\n  - stage trivy scan failed: lockfile MR for basic-ftp and follow-redirects, tar from the base image | old\n"
	todo := untitled(text)
	if len(todo) != 1 || !strings.HasPrefix(todo[2], "Hex 1.57.2") {
		t.Fatalf("untitled: %v", todo)
	}
	got := withTitles(text, "Here:\nL2 = - watch the hex fares import | 1.57.2 on prod; first import fine\nL4 = nope\nL9 = x | y", todo)
	want := "- Releases\n  - watch the hex fares import | 1.57.2 on prod; first import fine - ABC-7 https://gitlab.com/x/hex/-/merge_requests/3\n" +
		"    + a short done one\n  - short\n  - stage trivy scan failed: lockfile MR for basic-ftp and follow-redirects, tar from the base image | old\n"
	if got != want {
		t.Errorf("%q", got)
	}
}

func TestReworded(t *testing.T) {
	var s State
	day := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	s.Stamp(Parse("- Shop\n  - Hex 1.57.2 is on prod; first fares import ran fine at night, keep watching - ABC-7\n  - stage trivy scan failed: lockfile for basic-ftp and follow-redirects\n  - buy milk\n"), day)
	s.Stamp(Parse("- Shop\n  - watch the fares import | first one fine - ABC-7\n  - trivy scan failed on stage | lockfile for basic-ftp, follow-redirects\n  - walk the dog\n"), day.AddDate(0, 0, 9))
	for key, want := range map[string]time.Time{
		"watch the fares import | first one fine - abc-7":                       day,
		"trivy scan failed on stage | lockfile for basic-ftp, follow-redirects": day,
		"walk the dog": day.AddDate(0, 0, 9),
	} {
		if s.Seen[key] != stamp(want) {
			t.Errorf("%q: %v", key, s.Seen[key])
		}
	}
}
