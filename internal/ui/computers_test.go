package ui

import (
	"slices"
	"testing"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/project"
	"claude-terminus/internal/running"
	"claude-terminus/internal/server"
)

func TestPathsThere(t *testing.T) {
	c := newComputer(server.Known{Name: "attic"})
	if got := c.fullPath("~/shop"); got != "~/shop" {
		t.Errorf("without its home: %s", got)
	}
	c.about.Store(&server.Computer{Home: "/Users/ann"})
	for path, short := range map[string]string{"/Users/ann": "~", "/Users/ann/shop": "~/shop", "/Users/anna": "/Users/anna", "/srv": "/srv"} {
		if got := c.shortPath(path); got != short {
			t.Errorf("%s: %s", path, got)
		}
		if got := c.fullPath(short); got != path {
			t.Errorf("%s: %s", short, got)
		}
	}
	if got := c.fullPath("~/shop/"); got != "/Users/ann/shop" {
		t.Error(got)
	}
	if got := c.fullPath("/"); got != "/" {
		t.Error(got)
	}
}

func TestFoldersOf(t *testing.T) {
	var all []*claude.SessionInfo
	for _, cwd := range []string{"/a", "/h", "/b", "/a", "", "/c", "/d", "/e"} {
		all = append(all, &claude.SessionInfo{Cwd: cwd})
	}
	if got := foldersOf(all, "/h"); !slices.Equal(got, []string{"/a", "/b", "/c", "/d", "/h"}) {
		t.Error(got)
	}
}

func TestThisComputerFirst(t *testing.T) {
	all := []*running.Session{{Pid: 1, Host: "attic", Far: "x"}, {Pid: 1, Host: "desk"}}
	if l := runningTree(all); l[0].text != "desk" || l[3].text != "attic" {
		t.Errorf("%+v", l)
	}
}

func TestOfProject(t *testing.T) {
	on := &computer{}
	on.about.Store(&server.Computer{Home: "/Users/me"})
	here, there, other := &claude.SessionInfo{ID: "1", Cwd: claude.Home + "/shop"}, &claude.SessionInfo{ID: "2", Cwd: "/Users/me/shop/src"}, &claude.SessionInfo{ID: "3", Cwd: "/Users/me/shopping"}
	l := &launcher{w: &Window{project: &project.Project{Folder: claude.Home + "/shop"}}, where: map[*claude.SessionInfo]*computer{there: on, other: on}}
	l.sessions = []*claude.SessionInfo{here, there, other}
	if got := l.projectSessions(); len(got) != 2 || got[0] != here || got[1] != there {
		t.Errorf("%v", got)
	}
}
