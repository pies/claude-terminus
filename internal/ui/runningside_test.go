package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"claude-terminus/internal/project"
	"claude-terminus/internal/running"
)

func TestRunningTexts(t *testing.T) {
	s := &running.Session{Pid: 7, Cwd: "/x/shop", Host: "desk", App: running.Terminal, In: "Ptyxis", Memory: 300 << 20, CPU: 12.4,
		Others: 2, AWS: true, Profile: "shop-prod", Since: time.Now()}
	if got := appText(s); got != "Terminal (Ptyxis)" {
		t.Error(got)
	}
	if got := usesText(s); got != "300 MB · 12% CPU · 2 processes" {
		t.Error(got)
	}
	if tip := runningTip(s, "/x/shop", "Idle", false); !strings.Contains(tip, "/x/shop") || !strings.Contains(tip, "shop-prod") || strings.Contains(tip, "Click") {
		t.Error(tip)
	}
	s = &running.Session{Host: "desk", App: running.Server, Memory: 3 << 30, CPU: -1, Others: 1}
	if got := appText(s) + "; " + usesText(s); got != "Terminus Server; 3.0 GB · 1 process" {
		t.Error(got)
	}
	if s.Ours() != true || runningState("busy") != "working" || runningState("") != "idle" || runningState("waiting") != "waiting" {
		t.Error("states")
	}
}

func TestRunningTree(t *testing.T) {
	at := func(pid int, host, app string) *running.Session {
		return &running.Session{Pid: pid, Host: host, App: app, Memory: 1 << 20, CPU: 2}
	}
	var got []string
	for _, l := range runningTree([]*running.Session{at(1, "desk", running.Server), at(2, "attic", running.Server),
		at(3, "desk", running.Terminal), at(4, "desk", running.Server)}) {
		text := l.text + ": " + groupText(l.sessions)
		if l.depth == 2 {
			text = fmt.Sprint(l.sessions[0].Pid)
		}
		got = append(got, strings.Repeat("-", l.depth)+text)
	}
	want := []string{"attic: 1 MB · 2% CPU", "-Terminus Server: 1 MB · 2% CPU", "--2", "desk: 3 MB · 6% CPU",
		"-Terminal: 1 MB · 2% CPU", "--3", "-Terminus Server: 2 MB · 4% CPU", "--1", "--4"}
	if !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	if runningTree(nil) != nil {
		t.Error("lines for nothing")
	}
}

func TestRunningFlat(t *testing.T) {
	now := time.Now()
	at := func(pid int, host string, ago time.Duration) *running.Session {
		return &running.Session{Pid: pid, Host: host, App: running.Server, Since: now.Add(-ago)}
	}
	all := []*running.Session{at(1, "desk", time.Hour), at(2, "attic", time.Minute), at(4, "desk", time.Hour), at(3, "attic", time.Hour)}
	var got []int
	for _, l := range runningFlat(all) {
		if l.depth != 2 || len(l.sessions) != 1 {
			t.Errorf("not a session: %+v", l)
		}
		got = append(got, l.sessions[0].Pid)
	}
	if !slices.Equal(got, []int{2, 3, 1, 4}) {
		t.Error(got)
	}
	if all[0].Pid != 1 {
		t.Error("the sessions given were sorted too")
	}
}

func TestWindowOf(t *testing.T) {
	a := &App{}
	win := func(p *project.Project) *Window {
		w := &Window{app: a, project: p}
		a.windows = append(a.windows, w)
		return w
	}
	home := win(&project.Project{Folder: "/w/home", Sessions: []string{"s1", "s2"}})
	shop := win(&project.Project{Folder: "/w/shop"})
	till := win(&project.Project{Folder: "/w/shop/till"})
	none := win(nil)
	for _, c := range []struct {
		from    *Window
		id, cwd string
		want    *Window
	}{
		{home, "s1", "/w/shop", shop}, // its folder says more than where it was opened
		{home, "x", "/w/shop/till/src", till},
		{shop, "s2", "/tmp", home},
		{none, "x", "/tmp", none},
		{shop, "x", "/w/shopping", shop},
	} {
		if got := c.from.windowOf(c.id, c.cwd); got != c.want {
			t.Errorf("%s in %s: %+v", c.id, c.cwd, got.project)
		}
	}
	shop.closing = true
	if home.windowOf("x", "/w/shop") != home {
		t.Error("a window that closes")
	}
}
