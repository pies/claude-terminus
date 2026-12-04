package project

import (
	"fmt"
	"testing"
)

func TestHas(t *testing.T) {
	folder := &Project{Name: "a", Folder: "/w/shop", Sessions: []string{"s1"}}
	for _, c := range []struct {
		p       *Project
		id, cwd string
		want    bool
	}{
		{nil, "x", "/", true},
		{&Project{Name: "new"}, "x", "/", true},
		{folder, "s1", "/elsewhere", true},
		{folder, "x", "/w/shop", true},
		{folder, "x", "/w/shop/api", true},
		{folder, "x", "/w/shop2", false},
		{folder, "x", "/w", false},
		{folder, "x", "", false},
		{&Project{Name: "b", Folder: "/"}, "x", "/w", true},
		{&Project{Name: "c", Sessions: []string{"s1"}}, "x", "/w", false},
	} {
		if got := c.p.Has(c.id, c.cwd); got != c.want {
			t.Errorf("%+v has %q in %q: %v", c.p, c.id, c.cwd, got)
		}
	}
}

func TestRemember(t *testing.T) {
	p := &Project{}
	for i := range kept + 5 {
		p.Remember(fmt.Sprint(i))
		p.Remember(fmt.Sprint(i))
	}
	p.Remember("")
	if len(p.Sessions) != kept || p.Sessions[0] != "5" || p.Sessions[kept-1] != fmt.Sprint(kept+4) {
		t.Errorf("%d sessions, from %s", len(p.Sessions), p.Sessions[0])
	}
}
