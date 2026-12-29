package ui

import (
	"reflect"
	"testing"
)

func TestPlaceKeys(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range placeNames {
		k := p.place.key()
		if seen[k] {
			t.Errorf("two places are %q", k)
		}
		seen[k] = true
		if placeOf(k) != p.place {
			t.Errorf("%q comes back as %+v", k, placeOf(k))
		}
		if !knownPlace(p.place) {
			t.Errorf("%q unknown", k)
		}
	}
	if knownPlace(toolPlace{Side: "top"}) || knownPlace(toolPlace{}) {
		t.Error("a place that isn't one")
	}
	// The order among the icons doesn't make it another place.
	if !knownPlace(toolPlace{Side: "right", Second: true, Order: 3}) {
		t.Error("with an order")
	}
}

func TestDropPlace(t *testing.T) {
	const w, h = 1000, 800
	for _, c := range []struct {
		x, y float64
		want toolPlace
	}{
		{100, 100, toolPlace{Side: "left"}},
		{100, 500, toolPlace{Side: "left", Second: true}},
		{900, 100, toolPlace{Side: "right"}},
		{900, 500, toolPlace{Side: "right", Second: true}},
		{400, 700, toolPlace{Side: "bottom"}},
		{600, 700, toolPlace{Side: "bottom", Second: true}},
		{50, 790, toolPlace{Side: "bottom"}}, // the very bottom, also at a side
		{950, 790, toolPlace{Side: "bottom", Second: true}},
	} {
		got, m := dropPlace(c.x, c.y, w, h)
		if got != c.want {
			t.Errorf("%v,%v: %+v, want %+v", c.x, c.y, got, c.want)
		}
		for _, v := range m {
			if v < 0 || v > w {
				t.Errorf("%v,%v: margins %v", c.x, c.y, m)
			}
		}
	}
	// Nothing laid out yet: no division by zero.
	if p, _ := dropPlace(0, 0, 0, 0); p.Side == "" {
		t.Error("no place")
	}
}

func TestHeaderOrder(t *testing.T) {
	keys := []string{"name", "themes", "add", "sort", "search", "options"}
	id := func(s string) string { return s }
	if got := inOrder(keys, id, nil); !reflect.DeepEqual(got, keys) {
		t.Errorf("no order: %v", got)
	}
	// What the order names comes first, in its order; the rest after, as they were.
	got := inOrder(keys, id, []string{"search", "name", "gone"})
	if want := []string{"search", "name", "themes", "add", "sort", "options"}; !reflect.DeepEqual(got, want) {
		t.Errorf("%v", got)
	}
	if keys[0] != "name" {
		t.Error("the parts themselves were sorted")
	}
	moved, ok := moveKey(keys, "options", "themes", false)
	if want := []string{"name", "options", "themes", "add", "sort", "search"}; !ok || !reflect.DeepEqual(moved, want) {
		t.Errorf("before: %v", moved)
	}
	moved, ok = moveKey(keys, "name", "options", true)
	if want := []string{"themes", "add", "sort", "search", "options", "name"}; !ok || !reflect.DeepEqual(moved, want) {
		t.Errorf("after: %v", moved)
	}
	if _, ok := moveKey(keys, "name", "nothing", true); ok {
		t.Error("moved by something not there")
	}
	if keys[0] != "name" || len(keys) != 6 {
		t.Error("the keys themselves were changed")
	}
}

func TestToolsStateParts(t *testing.T) {
	hidden := map[string]map[string]bool{"todo": {"sort": true, "name": true, "add": false}, "feed": {}}
	list := hiddenList(hidden)
	if want := map[string][]string{"todo": {"name", "sort"}}; !reflect.DeepEqual(list, want) {
		t.Errorf("%v", list)
	}
	back := hiddenSet(list)
	if !back["todo"]["sort"] || !back["todo"]["name"] || back["todo"]["add"] || len(back) != 1 {
		t.Errorf("%v", back)
	}
	if hiddenList(nil) != nil {
		t.Error("nothing hidden: kept as nothing")
	}
	sizes := keptSizes(map[string]int{"left": 220, "right": 480, "bottom": 200, "left.split": 150})
	if want := map[string]int{"right": 480, "bottom": 200, "left.split": 150}; !reflect.DeepEqual(sizes, want) {
		t.Errorf("%v", sizes)
	}
}

func TestToolsFrom(t *testing.T) {
	// The defaults: To Do and Inbox at the left, the agent and what runs at the right, nothing shown.
	st := toolsFrom(windowState{})
	if st.Places["todo"] != (toolPlace{Side: "left"}) || st.Places["feed"] != (toolPlace{Side: "left", Second: true}) ||
		st.Places["agent"] != (toolPlace{Side: "right"}) || st.Places["running"] != (toolPlace{Side: "right", Second: true}) || len(st.Shown) != 0 || len(st.Sizes) != 0 {
		t.Errorf("%+v", st)
	}
	// A list at the right, open with its feed, its sizes kept.
	st = toolsFrom(windowState{TodoRight: true, TodoOpen: true, TodoWidth: 500, FeedHeight: 300})
	if st.Places["todo"].Side != "right" || st.Places["agent"].Side != "left" ||
		!reflect.DeepEqual(st.Shown, []string{"todo", "feed"}) || st.Sizes["right"] != 500 || st.Sizes["right.split"] != 300 {
		t.Errorf("%+v", st)
	}
	// The feed hidden; or alone, with the list closed.
	if st = toolsFrom(windowState{TodoOpen: true, FeedHidden: true}); !reflect.DeepEqual(st.Shown, []string{"todo"}) {
		t.Errorf("hidden feed: %v", st.Shown)
	}
	if st = toolsFrom(windowState{FeedAlone: true}); !reflect.DeepEqual(st.Shown, []string{"feed"}) {
		t.Errorf("feed alone: %v", st.Shown)
	}
}
