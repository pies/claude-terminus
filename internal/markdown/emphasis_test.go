package markdown

import (
	"fmt"
	"slices"
	"testing"
)

func TestEmphasis(t *testing.T) {
	for in, want := range map[string][]string{
		"a *bold* b":             {"bold 2-8"},
		"*one* *two*":            {"bold 0-5", "bold 6-11"},
		"_under_ and snake_case": {"underline 0-7"},
		"`x *y* z` *w*":          {"bold 10-13", "code 0-9"},
		"2 * 3 * 4":              nil,
		"ąę *ż*":                 {"bold 3-6"},
		"*not\nbold*":            nil,
	} {
		var got []string
		for _, s := range Emphasis(in) {
			got = append(got, fmt.Sprintf("%s %d-%d", s.Kind, s.From, s.To))
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%q: %v, not %v", in, got, want)
		}
	}
}
