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
	found := map[string]float64{"seeds": 1, "totals": 1, "discounts": 2, "report": 2}
	score := func(it *todo.Item) float64 { return found[todo.Same(it.Text)] }
	out, _ := rank(items, score, true)
	if want := "Shop discounts totals logo Report Garden seeds beds"; texts(out) != want {
		t.Errorf("%q, not %q", texts(out), want)
	}
	out, _ = rank(todo.Parse("- Shop\n  - a\n  - b\n\n- Garden\n  - c\n"), func(it *todo.Item) float64 {
		return map[string]float64{"shop": 1, "b": 2}[todo.Same(it.Text)]
	}, true)
	if want := "Shop b a Garden c"; texts(out) != want {
		t.Errorf("a found theme: %q, not %q", texts(out), want)
	}
	if texts(items) != "Garden seeds beds Shop totals discounts logo Report" {
		t.Error("the list itself was changed")
	}
}
