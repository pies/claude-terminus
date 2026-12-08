package ui

import (
	"strings"
	"testing"

	"claude-terminus/internal/todo"
)

func TestKeepItems(t *testing.T) {
	items := todo.Parse("- Garden\n  - seeds\n  - beds\n\n- Shop\n  - totals\n  - discounts\n  - logo\n\n- Report\n")
	found := map[string]int{"seeds": 1, "totals": 1, "discounts": 3, "report": 2}
	var got []string
	var walk func([]*todo.Item)
	walk = func(items []*todo.Item) {
		for _, it := range items {
			got = append(got, it.Text)
			walk(it.Children)
		}
	}
	walk(keepItems(items, found))
	if want := "Shop discounts totals Report Garden seeds"; strings.Join(got, " ") != want {
		t.Errorf("%q, not %q", strings.Join(got, " "), want)
	}
	got = nil
	walk(keepItems(todo.Parse("- Shop\n  - a\n  - b\n"), map[string]int{"shop": 1, "b": 2}))
	if want := "Shop b a"; strings.Join(got, " ") != want {
		t.Errorf("a found theme: %q, not %q", strings.Join(got, " "), want)
	}
}
