package ui

import (
	"strings"
	"testing"

	"claude-terminus/internal/todo"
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
