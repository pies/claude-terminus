package ui

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func TestReleases(t *testing.T) {
	Changelog = "# What's New\n\n## 1.10.0\n\n- New\n\n## 1.9.2\n\n- Fix\n\n### Get it\n\n- More\n\n## 1.0.0\n\nFirst\n"
	r := releases()
	if len(r) != 3 || r[0].version != "1.10.0" || r[1].notes != "- Fix\n\n### Get it\n\n- More" || AppVersion() != "1.10.0" {
		t.Fatalf("%q", r)
	}
	for _, c := range []struct {
		a, b string
		want bool
	}{{"1.10.0", "1.9.2", true}, {"1.9.2", "1.10.0", false}, {"1.1.1", "1.1.1", false}, {"1.2", "1.1.9", true}} {
		if newer(c.a, c.b) != c.want {
			t.Errorf("newer(%s, %s) != %v", c.a, c.b, c.want)
		}
	}
}

func TestCapital(t *testing.T) {
	for in, want := range map[string]string{
		"drawer boxes": "Drawer boxes", "Search": "Search", "iPhone repair": "iPhone repair",
		"go.mod updates": "go.mod updates", "ninozaur.com": "ninozaur.com", "follow-up calls": "Follow-up calls",
		"ąka": "Ąka", "vipserv migration": "Vipserv migration", "home:": "Home:", "": "", "2027 plans": "2027 plans",
	} {
		if got := capital(in); got != want {
			t.Errorf("capital(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNotesIn(t *testing.T) {
	got := notesIn("First.\n\n### To Do\n\n- **Wait.** For `it`.\n- **Alone**\n")
	want := []note{{text: "First."}, {heading: "To Do"}, {title: "Wait", text: "For `it`."}, {title: "Alone"}}
	if !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
}

// Each item of the changelog has a short title, and not much more.
func TestChangelogIsShort(t *testing.T) {
	data, err := os.ReadFile("../../CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(line, "- ") {
			continue
		}
		n := notesIn(line)[0]
		if n.title == "" || len([]rune(n.title)) > 60 || len([]rune(n.text)) > 200 {
			t.Errorf("wants a title of at most 60 characters and a text of at most 200: %s", line)
		}
	}
}
