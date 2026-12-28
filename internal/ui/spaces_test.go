package ui

import (
	"strings"
	"testing"

	"claude-terminus/internal/project"
	"claude-terminus/internal/server"
)

func keyed(text string) (out []tabState) {
	for _, k := range strings.Fields(text) {
		out = append(out, tabState{Key: k, Cwd: "/"})
	}
	return out
}

func (st *layoutState) text() string {
	if len(st.Sides) > 0 {
		return "(" + st.Sides[0].text() + "|" + st.Sides[1].text() + ")"
	}
	out := ""
	for i, t := range st.Tabs {
		if i == st.Selected {
			out += "*"
		}
		out += t.Key
	}
	return out
}

func TestLayoutWith(t *testing.T) {
	split := func() *layoutState {
		return &layoutState{Split: "h", Sides: []*layoutState{{Tabs: keyed("a b"), Selected: 1}, {Tabs: keyed("c d")}}}
	}
	for _, c := range [][2]string{
		{"a b c d", "(a*b|*cd)"},
		{"a x b c d", "(ax*b|*cd)"},
		{"a b c y d", "(a*b|*cyd)"},
		{"b c d", "(*b|*cd)"},
		{"a b d", "(a*b|*d)"},
		{"x a b c d", "(xa*b|*cd)"},
		{"a b", "(a*b|)"},
	} {
		if got := split().with(keyed(c[0])).text(); got != c[1] {
			t.Errorf("%s: %s, not %s", c[0], got, c[1])
		}
	}
	if got := (*layoutState)(nil).with(keyed("a")).text(); got != "*a" {
		t.Error(got)
	}
}

func TestSpaceCalls(t *testing.T) {
	var y spaceSync
	y.load(&syncState{Epoch: "e", Spaces: []project.Space{{ID: "gone", Seq: 1}, {ID: "same", Seq: 2, Tabs: keyed("a")}, {ID: "new", Seq: 3}}})
	st := &state{Windows: []windowState{{ID: "same", Closed: 7, Layout: &layoutState{Tabs: keyed("a")}}, {ID: "empty"}},
		Closed: []windowState{{ID: "new", Closed: 5, Project: &project.Project{Name: "Shop"}}, {ID: "more", Closed: 5, Project: &project.Project{Name: "Garden"}}}}
	calls := y.calls(spacesOf(st), project.Defaults{Mode: "auto"})
	var got []string
	for _, c := range calls {
		if c.Space != nil {
			got = append(got, c.Do+" "+c.Space.ID)
		} else {
			got = append(got, c.Do+" "+c.Text)
		}
		r := &server.Reply{}
		if c.Space != nil {
			s := *c.Space
			s.Seq += 10
			r.Spaces = &server.Workspace{Spaces: []project.Space{s}}
		}
		y.sent(c, r)
	}
	if s := strings.Join(got, ", "); s != "space-drop gone, space-put more, space-put new, space-defaults " || calls[2].Space.Seq != 3 {
		t.Error(s)
	}
	if left := y.calls(spacesOf(st), project.Defaults{Mode: "auto"}); len(left) != 0 {
		t.Errorf("%+v", left)
	}
	var again spaceSync
	again.load(y.state())
	if left := again.calls(spacesOf(st), project.Defaults{Mode: "auto"}); len(left) != 0 || again.epoch != "e" {
		t.Errorf("after a restart: %+v", left)
	}
}
