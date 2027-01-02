package ui

import (
	"slices"
	"testing"

	"terminus/internal/project"
)

// A tab, the group A with two tabs, a tab, and B folded with two (none of them shows).
func someItems() ([]stripItem, *groupChip, *groupChip) {
	a, b := &groupChip{}, &groupChip{}
	return []stripItem{
		{from: 0, to: 100, index: 0},
		{from: 100, to: 140, chip: true, of: a, index: 1, first: 1, past: 3},
		{from: 140, to: 240, of: a, index: 1, first: 1, past: 3},
		{from: 240, to: 340, of: a, index: 2, first: 1, past: 3, last: true},
		{from: 340, to: 440, index: 3},
		{from: 440, to: 480, chip: true, of: b, index: 4, first: 4, past: 6, folded: true, last: true},
	}, a, b
}

func TestSpotAt(t *testing.T) {
	items, a, b := someItems()
	for _, test := range []struct {
		x     float64
		whole bool
		index int
		into  *groupChip
		side  string
	}{
		{10, false, 0, nil, "before"},
		{90, false, 1, nil, "after"},
		{105, false, 1, nil, "before"}, // before the group's name: not in it
		{135, false, 1, a, "after"},    // after it: its first tab
		{150, false, 1, a, "before"},
		{230, false, 2, a, "after"},
		{300, false, 3, a, "after"},   // the last one of the group
		{335, false, 3, nil, "after"}, // and out of it
		{350, false, 3, nil, "before"},
		{442, false, 4, nil, "before"},
		{460, false, 6, b, "into"}, // into a folded one
		{478, false, 6, nil, "after"},
		{900, false, 6, nil, "after"}, // past the end
		{150, true, 1, nil, "before"}, // a group never goes into another
		{300, true, 3, nil, "after"},
		{470, true, 6, nil, "after"},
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
	mine := project.Space{ID: "w", Tabs: []project.Tab{{Key: "k", Group: "g"}}, Groups: []project.Group{{ID: "g", Name: "G"}}}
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
