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
