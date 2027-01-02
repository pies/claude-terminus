package ui

import (
	"slices"
	"testing"

	"terminus/internal/project"
)

// A tab, the group A with three tabs, a tab, and B folded with two (only the first shows).
func someItems() ([]stripItem, *tabGroup, *tabGroup) {
	a, b := &tabGroup{}, &tabGroup{project.Group{Folded: true}}
	return []stripItem{
		{from: 0, to: 100, index: 0},
		{from: 100, to: 200, group: a, index: 1, first: 1, past: 4},
		{from: 200, to: 300, group: a, index: 2, first: 1, past: 4},
		{from: 300, to: 400, group: a, index: 3, first: 1, past: 4, last: true},
		{from: 400, to: 500, index: 4},
		{from: 500, to: 600, group: b, index: 5, first: 5, past: 7, last: true},
	}, a, b
}

func TestDropSpot(t *testing.T) {
	items, a, b := someItems()
	for _, test := range []struct {
		x     float64
		whole bool
		index int
		into  *tabGroup
		side  string
	}{
		{10, false, 0, nil, "before"},
		{50, false, 1, nil, "into"}, // the two become a group
		{90, false, 1, nil, "after"},
		{110, false, 1, nil, "before"}, // before the group's first: not in it
		{180, false, 2, a, "after"},    // after it: in it
		{220, false, 2, a, "before"},
		{280, false, 3, a, "after"},
		{360, false, 4, a, "after"},   // the last one of the group
		{395, false, 4, nil, "after"}, // and out of it
		{510, false, 5, nil, "before"},
		{550, false, 7, b, "into"}, // into a folded one
		{590, false, 7, nil, "after"},
		{900, false, 7, nil, "after"}, // past the end
		{50, true, 1, nil, "after"},   // a group never goes into another, or makes one
		{150, true, 1, nil, "before"},
		{300, true, 4, nil, "after"},
		{570, true, 7, nil, "after"},
	} {
		got := dropSpot(items, test.x, test.whole)
		if got.index != test.index || got.into != test.into || got.side != test.side {
			t.Errorf("at %v (group: %v): %+v, want %+v", test.x, test.whole, got, test)
		}
	}
	if got := dropSpot(nil, 10, false); got.index != 0 || got.on != -1 {
		t.Errorf("an empty bar: %+v", got)
	}
}

func TestAstray(t *testing.T) {
	a, b := &tabGroup{}, &tabGroup{project.Group{ID: "b"}}
	order := []*tabGroup{a, nil, a, b, a, b}
	for range 10 {
		from, to := astray(order)
		if from < 0 {
			break
		}
		g := order[from]
		order = slices.Insert(slices.Delete(order, from, from+1), to, g)
	}
	if want := []*tabGroup{a, a, a, nil, b, b}; !slices.Equal(order, want) {
		t.Errorf("gathered: %v, want %v", order, want)
	}
}

// A server that is too old for groups must not be sent them again and again.
func TestGroupsAndOldServer(t *testing.T) {
	mine := project.Space{ID: "w", Tabs: []project.Tab{{Key: "k", Group: "g"}}, Groups: []project.Group{{ID: "g", Color: "red"}}}
	y := &spaceSync{known: map[string]project.Space{"w": mine.Ungrouped()}}
	here := map[string]project.Space{"w": mine}
	if calls := y.calls(here, y.defaults); len(calls) != 0 {
		t.Errorf("sent to an old server: %+v", calls)
	}
	y.groups = true
	calls := y.calls(here, y.defaults)
	if len(calls) != 1 || len(calls[0].Space.Groups) != 1 || calls[0].Space.Tabs[0].Group != "g" {
		t.Errorf("not sent: %+v", calls)
	}
}
