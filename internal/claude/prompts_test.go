package claude

import (
	"slices"
	"testing"
)

func TestRankedNames(t *testing.T) {
	names := []string{"deploy:decommission", "autocompact", "chrome-move", "x:compare", "compact"}
	same := func(s string) string { return s }
	for q, want := range map[string][]string{
		"com": {"compact", "x:compare", "deploy:decommission", "autocompact", "chrome-move"},
		"":    names,
		"zz":  nil,
	} {
		if got := RankedNames(names, q, same); !slices.Equal(got, want) {
			t.Errorf("%q: %q", q, got)
		}
	}
	if names[0] != "deploy:decommission" {
		t.Error("the list itself was sorted")
	}
}
