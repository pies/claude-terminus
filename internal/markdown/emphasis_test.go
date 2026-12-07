package markdown

import (
	"fmt"
	"slices"
	"testing"
)

func TestEmphasis(t *testing.T) {
	for in, want := range map[string][]string{
		"a *bold* b":          {"bold 2-8"},
		"*one* *two*":         {"bold 0-5", "bold 6-11"},
		"_it_ and snake_case": {"italic 0-4"},
		"`x *y* z` *w*":       {"bold 10-13", "code 0-9"},
		"2 * 3 * 4":           nil,
		"ąę *ż*":              {"bold 5-9"},
		"*not\nbold*":         nil,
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

func TestUserMarkup(t *testing.T) {
	for in, want := range map[string]string{
		"a *b* _c_ d":     "a <b>b</b> <i>c</i> d",
		"*_both_*":        "<b><i>both</i></b>",
		"`a*b*` & *x*":    `<span background="#808080" bgalpha="22%"><span size="45%"> </span>a*b*<span size="45%"> </span></span> &amp; <b>x</b>`,
		"snake_case_name": "snake_case_name",
		"2 * 3 * 4 <b>":   "2 * 3 * 4 &lt;b&gt;",
	} {
		if got := UserMarkup(in, t.TempDir()); got != want {
			t.Errorf("%q: %q, not %q", in, got, want)
		}
	}
}
