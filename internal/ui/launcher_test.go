package ui

import (
	"slices"
	"testing"
	"time"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/project"
)

func TestOpenTabScore(t *testing.T) {
	tab := openTab{place: "Shop", info: claude.SessionInfo{ID: "abc", Cwd: "/home/x/api", Title: "Fix the checkout", Prompt: "gift cards fail"}}
	file := openTab{place: "This window", file: "/home/x/docs/plan.md", info: claude.SessionInfo{Title: "plan.md", Cwd: "/home/x"}}
	for _, q := range []string{"checkout", "shop", "SHOP checkout", "gift", "api"} {
		if tab.score(q) == 0 {
			t.Errorf("%q doesn't find the tab", q)
		}
	}
	if tab.score("checkout nowhere") != 0 {
		t.Error("a word that is nowhere finds the tab")
	}
	if tab.score("checkout") <= tab.score("gift") {
		t.Error("the title should count more than the prompt")
	}
	if file.score("docs") == 0 || file.score("plan") == 0 {
		t.Error("a file isn't found by its folder and name")
	}
}

func TestOpenTabTitle(t *testing.T) {
	for icon, want := range map[string]string{"": "x", "📞": "📞 x", project.Mascot: "x"} {
		if got := (openTab{icon: icon, info: claude.SessionInfo{Title: "x"}}).title(); got != want {
			t.Errorf("%q: %q", icon, got)
		}
	}
}

func TestParkedTab(t *testing.T) {
	a, p := &App{}, &project.Project{Name: "Shop"}
	c := a.parkedTab(p, tabState{ID: "abc", Cwd: "/home/x/api"})
	if c.info.Title != "api" || c.place != "Shop (closed)" || c.info.ID != "abc" {
		t.Errorf("session: %+v", c)
	}
	f := a.parkedTab(p, tabState{File: "/home/x/plan.md", Cwd: "/home/x"})
	if f.info.Title != "plan.md" || f.info.ID != "" {
		t.Errorf("file: %+v", f)
	}
}

func TestWithSessions(t *testing.T) {
	now := time.Now()
	tabs := []openTab{{info: claude.SessionInfo{ID: "old", Title: "mine"}}, {info: claude.SessionInfo{ID: "new"}}, {file: "/x"}}
	withSessions(tabs, []*claude.SessionInfo{{ID: "old", Title: "other", Prompt: "p", Time: now.Add(-time.Hour)}, {ID: "new", Time: now}})
	if tabs[0].info.ID != "new" || tabs[1].info.ID != "old" || tabs[2].file != "/x" {
		t.Errorf("order: %+v", tabs)
	}
	if tabs[1].info.Title != "mine" || tabs[1].info.Prompt != "p" {
		t.Errorf("the tab keeps its title and gets the prompt: %+v", tabs[1].info)
	}
}

func TestRanked(t *testing.T) {
	got, best := ranked([]int{1, 0, 3, 2}, func(n int) int { return n })
	if !slices.Equal(got, []int{3, 2, 1}) || best != 3 {
		t.Error(got, best)
	}
}

func TestLayoutTabs(t *testing.T) {
	st := &layoutState{Sides: []*layoutState{{Tabs: []tabState{{ID: "a", Cwd: "/x"}}}, {Tabs: []tabState{{ID: "b", Cwd: "/x"}, {ID: "c", Cwd: "/y"}}}}}
	if st.tabs() != 3 || len(st.folders()) != 2 || (*layoutState)(nil).tabs() != 0 {
		t.Error(st.all(), st.folders())
	}
}
