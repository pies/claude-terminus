package project

import (
	"slices"
	"strings"
	"testing"
)

func tabs(text string) (out []Tab) { // "a b=draft"
	for _, w := range strings.Fields(text) {
		key, draft, _ := strings.Cut(w, "=")
		out = append(out, Tab{Key: key, Cwd: "/", Draft: draft})
	}
	return out
}

func text(all []Tab) string {
	var out []string
	for _, t := range all {
		s := t.Key
		if t.Draft != "" {
			s += "=" + t.Draft
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

func TestMergeTabs(t *testing.T) {
	for _, c := range []struct{ name, base, mine, theirs, want string }{
		{"nothing", "a b", "a b", "a b", "a b"},
		{"they add", "a b", "a b", "a x b", "a x b"},
		{"both add", "a b", "a y b", "a b x", "a y b x"},
		{"I add first", "a", "y a", "a x", "y a x"},
		{"they close", "a b", "a b", "b", "b"},
		{"I close, they write", "a b", "b", "a=hi b", "b"},
		{"I move, they add", "a b c", "c a b", "a x b c", "c a x b"},
		{"they move", "a b c", "a b c", "c a b", "c a b"},
		{"both write", "a b", "a=me b", "a b=they", "a=me b=they"},
		{"the same", "a", "a=me", "a=they", "a=me"},
		{"I empty", "a=hi", "a", "a=hi", "a"},
		{"no base", "", "a=me b", "a=they c", "a=me b c"},
	} {
		if got := text(mergeTabs(tabs(c.base), tabs(c.mine), tabs(c.theirs))); got != c.want {
			t.Errorf("%s: %q, not %q", c.name, got, c.want)
		}
	}
}

func TestMerge(t *testing.T) {
	base := Space{ID: "s", Seq: 3, Project: &Project{Name: "Shop", Folder: "/shop", Sessions: []string{"1"}}, Tabs: tabs("a")}
	mine, theirs := base, base
	mine.Project = &Project{Name: "Shop", Folder: "/new", Sessions: []string{"1", "2"}}
	theirs.Seq = 5
	theirs.Project = &Project{Name: "Store", Folder: "/shop", Icon: "🛒", Sessions: []string{"1", "3"}}
	got := Merge(base, mine, theirs)
	if p := got.Project; got.Seq != 5 || p.Name != "Store" || p.Folder != "/new" || p.Icon != "🛒" || strings.Join(p.Sessions, "") != "132" {
		t.Errorf("%+v %+v", got, p)
	}
	if !got.Same(got) || got.Same(base) {
		t.Error("Same")
	}
	mine.Project = nil // its name was taken away
	theirs.Project = base.Project
	if Merge(base, mine, theirs).Project != nil {
		t.Error("the name is back")
	}
	if d := MergeDefaults(Defaults{Mode: "plan"}, Defaults{Mode: "plan", AutoIcons: true}, Defaults{Account: "work"}); d != (Defaults{Account: "work", AutoIcons: true}) {
		t.Errorf("%+v", d)
	}
}

func TestMergeGroups(t *testing.T) {
	g := Group{ID: "g", Name: "Work", Color: "blue"}
	base := Space{ID: "w", Tabs: []Tab{{Key: "a", Group: "g"}, {Key: "b"}}, Groups: []Group{g}}
	mine, theirs := base, base
	mine.Groups = []Group{{ID: "g", Name: "Work", Color: "red"}}
	theirs.Groups = []Group{{ID: "g", Name: "Play", Color: "blue"}, {ID: "h", Name: "New"}}
	theirs.Tabs = []Tab{{Key: "a", Group: "g"}, {Key: "b", Group: "h"}}
	got := Merge(base, mine, theirs)
	want := []Group{{ID: "g", Name: "Play", Color: "red"}, {ID: "h", Name: "New"}}
	if !slices.Equal(got.Groups, want) || got.Tabs[1].Group != "h" {
		t.Errorf("%+v, want %+v", got, want)
	}
	theirs = base // its last tab leaves it: it is gone
	theirs.Tabs, theirs.Groups = []Tab{{Key: "a"}, {Key: "b"}}, nil
	if got := Merge(base, base, theirs); len(got.Groups) != 0 || !got.Same(theirs) {
		t.Errorf("%+v, want %+v", got, theirs)
	}
}
