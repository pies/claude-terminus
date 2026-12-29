package ui

import (
	"strings"
	"testing"

	"terminus/internal/todo"
)

func texts(items []*todo.Item) string {
	var out []string
	var walk func([]*todo.Item)
	walk = func(items []*todo.Item) {
		for _, it := range items {
			out = append(out, it.Text)
			walk(it.Children)
		}
	}
	walk(items)
	return strings.Join(out, " ")
}

func TestRank(t *testing.T) {
	items := todo.Parse("- Garden\n  - seeds\n  - beds\n\n- Shop\n  - totals\n  - discounts\n  - logo\n\n- Report\n")
	// a theme ranks by its tasks: the newest task, not the theme's own line
	age := map[string]float64{"garden": 1, "seeds": 5, "beds": 2, "shop": 1, "totals": 3, "discounts": 4, "logo": 3, "report": 1}
	out := rank(items, func(it *todo.Item) float64 { return age[todo.Same(it.Text)] }, false)
	if want := "Garden seeds beds Shop discounts totals logo Report"; texts(out) != want {
		t.Errorf("newest: %q", texts(out))
	}
	out = rank(items, func(it *todo.Item) float64 { return age[todo.Same(it.Text)] }, true)
	// themes by their newest task, least recently added to first (Shop 4 before Garden 5)
	if want := "Report Shop totals logo discounts Garden beds seeds"; texts(out) != want {
		t.Errorf("oldest: %q", texts(out))
	}
	if texts(items) != "Garden seeds beds Shop totals discounts logo Report" {
		t.Error("the list itself was changed")
	}
}

func TestByName(t *testing.T) {
	items := withOthers(todo.Parse("- Call home\n\n- shop\n  - totals\n  - logo\n\n- Garden\n  - seeds\n  - beds\n\n- Zoo\n  - visit\n"))
	age := map[string]float64{"totals": 3, "logo": 1, "seeds": 5, "beds": 7, "visit": 1, "call home": 1}
	out := byName(items, func(it *todo.Item) float64 { return age[todo.Same(it.Text)] })
	if want := "Garden seeds beds shop logo totals Zoo visit Other tasks Call home"; texts(out) != want {
		t.Errorf("%q", texts(out))
	}
	if sortOf("latest") != "" || sortOf("newest") != "newest" {
		t.Error("sortOf")
	}
}

func TestRankKeepsSteps(t *testing.T) {
	items := todo.Parse("- Shop\n  - release\n    - tag\n    - email\n  - logo\n")
	age := map[string]float64{"release": 1, "tag": 1, "email": 9, "logo": 5}
	out := rank(items, func(it *todo.Item) float64 { return age[todo.Same(it.Text)] }, false)
	if want := "Shop release tag email logo"; texts(out) != want {
		t.Errorf("%q", texts(out))
	}
}

func TestPrioritized(t *testing.T) {
	items := todo.Parse("- Shop ^aaaa\n  - Totals ^bbbb\n  - Search ^cccc\n\n- Home ^dddd\n  - Plants ^eeee\n\n- Garden ^ffff\n  - Weeds ^gggg\n")
	got := prioritized(items, map[string]int{"cccc": 3, "eeee": 1, "ffff": 2})
	var order []string
	for _, it := range got {
		order = append(order, it.ID)
		for _, c := range it.Children {
			order = append(order, " "+c.ID)
		}
	}
	// Home (its task is P1), Garden (P2 itself), Shop (its task P3), with Search before Totals
	if want := "dddd, eeee,ffff, gggg,aaaa, cccc, bbbb"; strings.Join(order, ",") != want {
		t.Errorf("%s", strings.Join(order, ","))
	}
}

func TestSubCounts(t *testing.T) {
	items := todo.Parse("- Shop ^aaaa\n  - Release ^bbbb\n    + Tag ^cccc\n    - Email ^dddd\n      - Draft ^eeee\n  - Logo ^ffff\n")
	got := subCounts(items)
	// Not the theme; a task, and a subtask with its own steps.
	if len(got) != 2 || got["bbbb"] != [2]int{1, 2} || got["dddd"] != [2]int{0, 1} {
		t.Errorf("%v", got)
	}
	// Counted on the whole list: what Show Done Tasks hides still counts.
	if got := subCounts(todo.OpenOnly(items)); got["bbbb"] != [2]int{0, 1} {
		t.Errorf("open only: %v", got)
	}
}

func TestIsTheme(t *testing.T) {
	items := todo.Parse("- Shop\n  - Release\n    - Tag\n\n- Loose task\n")
	if !todo.WholeTheme(items[0], "") {
		t.Error("a heading with tasks")
	}
	if todo.WholeTheme(items[0].Children[0], "Shop") || todo.WholeTheme(items[1], "") {
		t.Error("a task, with steps or loose, is not a theme")
	}
}
