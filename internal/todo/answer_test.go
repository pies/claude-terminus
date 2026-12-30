package todo

import (
	"errors"
	"log/slog"
	"math/rand/v2"
	"strings"
	"testing"
)

func TestReadItem(t *testing.T) {
	for in, want := range map[string]string{
		"  - Fix it":              "  - Fix it",
		"  -     Fix it":          "  - Fix it",
		"  -\tFix it":             "  - Fix it",
		"\u00a0\u2003- Fix it":    "  - Fix it",
		"  -\u202fFix\u200b it":   "  - Fix it",
		"-Fix it":                 "- Fix it",
		"* Fix it":                "- Fix it",
		"  • Fix it ^aaaa":        "  - Fix it ^aaaa",
		"– Fix it":                "- Fix it",
		"1. Fix it":               "- Fix it",
		"## Shop":                 "- Shop",
		"- [ ] Fix it":            "- Fix it",
		"- [x] Fix it":            "+ Fix it",
		"+ Done":                  "+ Done",
		"  L7 - Fix it":           "- Fix it",
		"  Fix it ^aaaa":          "  - Fix it ^aaaa",
		"- -5 degrees":            "- -5 degrees",
		"- Look | 1.5 is out - A": "- Look | 1.5 is out - A",
		"-":                       "", "- [ ]": "", "- ^aaaa": "", "": "", "Here is the list": "", "-5 degrees": "", "**Shop**": "",
	} {
		got, _, ok := readItem(in)
		if !ok {
			got = ""
		}
		if got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

const some = "- Shop ^aaaa\n  - Fix the cart ^bbbb\n  - Paint the sign ^cccc\n\n- Home ^dddd\n  - Water the plants ^eeee\n"

func TestEditsAsClaudeMeansThem(t *testing.T) {
	without := strings.Replace(some, "  - Paint the sign ^cccc\n", "", 1)
	painted := strings.Replace(some, "Paint the sign", "Paint it", 1)
	added := strings.Replace(some, "^cccc\n", "^cccc\n  - Look around the old town\n", 1)
	for in, want := range map[string]string{
		"L3 x":                                  without,
		"L3 =   -     x":                        without, // the user's: "a line that isn't an item"
		"L3 = - x":                              without,
		"L3 = x":                                without,
		"L3: X (done)":                          without,
		"- L3 x":                                without,
		"L2-L3 x":                               strings.Replace(without, "  - Fix the cart ^bbbb\n", "", 1),
		"L3 =   -\tPaint it":                    painted,
		"L3 = Paint it":                         painted,
		"L3   - Paint it ^cccc":                 painted,
		"L3 = * Paint it":                       painted,
		"L3 + - Look around the old town":       added,
		"L3 +   -     Look around the old town": added,
		"L3 + - [ ] Look around the old town\nI hope it helps": added,
		"L3 =   -":     some, // nothing to put there: it stays
		"L3 = - ^cccc": some,
		"none":         some, "- none": some, "": some,
		"L2 + - x\nL3 + - Look around the old town": added,
	} {
		got, err := applyEdits(some, in)
		if err == nil {
			got, err = checkFile(got, some, 2)
		}
		var bad badAnswer
		if want == some && errors.As(err, &bad) {
			continue // nothing in it: also fine, nothing changes
		}
		if err != nil || got != want {
			t.Errorf("%q: %v\n%s", in, err, got)
		}
	}
	// A new one after a line that isn't there comes last, and one without a number with the one before.
	got, _ := applyEdits(some, "L99 +   - Sweep\n    - The stairs\nL3 - 5 x")
	if !strings.Contains(got, "  - Water the plants ^eeee\n  - Sweep\n    - The stairs\n") || !strings.Contains(got, "  - 5 x ^cccc\n") || !strings.Contains(got, "Home") {
		t.Errorf("%s", got)
	}
}

func TestFileAsClaudeMeansIt(t *testing.T) {
	got, err := checkFile("Here it is:\n\n* Shop ^aaaa\n    -     x\n  -\tFix the cart, which\n    counts wrong\n  Paint the sign ^cccc\n-\n\n\n\n- Home ^dddd\n  1. Water the plants", some, 2)
	if want := "- Shop ^aaaa\n\n  - Fix the cart, which counts wrong\n  - Paint the sign ^cccc\n\n- Home ^dddd\n  - Water the plants\n"; err != nil || strings.ReplaceAll(got, "\n\n  -", "\n  -") != strings.ReplaceAll(want, "\n\n  -", "\n  -") {
		t.Errorf("%v\n%s", err, got)
	}
	if got, err := checkFile("- a\n  - x\n- b\n", "- a\n  - x\n", 2); err != nil || !strings.Contains(got, "  - x\n") {
		t.Errorf("the user's own x: %v %q", err, got)
	}
}

func TestUnusableAnswersAreQuiet(t *testing.T) {
	c := newTestCompiler(t)
	for n, want := range []string{"", "", "no list"} {
		c.failed(unusable("no list"))
		if c.Error != want || c.forced != (n == 0) && n < 1 {
			t.Errorf("after %d: %q", n+1, c.Error)
		}
		c.forced = false
	}
	c.bad, c.Error = 0, ""
	c.failed(errors.New("not logged in"))
	if c.Error == "" {
		t.Error("a real failure must show")
	}
}

// Whatever Claude writes, the list has only items after it, or the answer is quietly unusable.
func TestAnyAnswerLeavesItems(t *testing.T) {
	bits := []string{"L", "L3", "L0", "L99", "1", "9999999999999999999999", " ", "  ", "\t", "\n", "\n\n", "\r", "-", "- ", "+", "*", "•", "—", "x", "X", "=", ":", "[ ]", "[x]", "#", "## ", "1. ", "^aaaa", " ^bbbb",
		"Shop", "a task | details", "\u00a0", "\u200b", "\u2028", "\xff", "&nbsp;", "```", "none", " #reply", "**", "."}
	rnd := rand.New(rand.NewPCG(1, 2))
	was := slog.Default()
	defer slog.SetDefault(was)
	slog.SetDefault(slog.New(slog.DiscardHandler)) // it says what it leaves out
	for range 30000 {
		var b strings.Builder
		for range 1 + rnd.IntN(14) {
			b.WriteString(bits[rnd.IntN(len(bits))])
		}
		said := oneDash(plainSpaces(b.String()))
		edited, err := applyEdits(some, said)
		if err == nil {
			edited, err = checkFile(edited, some, 2)
		}
		file, err2 := checkFile(said, some, 2)
		for _, r := range []struct {
			text string
			err  error
		}{{edited, err}, {file, err2}} {
			var bad badAnswer
			if r.err != nil && !errors.As(r.err, &bad) {
				t.Fatalf("%q: %v", said, r.err)
			}
			for _, l := range lines(r.text) {
				if r.err == nil && l != "" && !lineRE.MatchString(l) {
					t.Fatalf("%q leaves %q", said, l)
				}
			}
		}
	}
}
