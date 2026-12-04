package lineedit

import (
	"strings"
	"testing"
)

// typed plays keys ("C-u", "M-y", "backspace") on a text where | is the cursor.
func typed(e *Editor, in string, keys ...string) string {
	before, after, _ := strings.Cut(in, "|")
	t, cur := []rune(before+after), len([]rune(before))
	for _, k := range keys {
		name, ctrl := strings.CutPrefix(k, "C-")
		name, alt := strings.CutPrefix(name, "M-")
		if ed, ok := e.Key(string(t), cur, name, ctrl, alt); ok {
			t = []rune(string(t[:ed.From]) + ed.Text + string(t[ed.To:]))
			cur = ed.Cursor
		}
	}
	return string(t[:cur]) + "|" + string(t[cur:])
}

func TestKeys(t *testing.T) {
	for _, c := range []struct{ in, keys, want string }{
		{"one\ntwo| x", "C-a", "one\n|two x"},
		{"one\nt|wo\nx", "C-e", "one\ntwo|\nx"},
		{"żółć |gęś", "M-b", "|żółć gęś"},
		{"żółć| gęś", "M-f", "żółć gęś|"},
		{"ab|c", "C-h", "a|c"},
		{"ab|c", "C-d", "ab|"},
		{"|", "C-h C-d C-w C-k C-y", "|"},
		{"one two|", "C-u C-y C-y", "one twoone two|"},
		{"a b c  |", "C-w C-w C-y", "a b c  |"}, // cuts in a row are one
		{"a\n|b", "C-k C-y", "a\nb|"},
		{"a|\nb", "C-k", "a|b"},
		{"x y|", "C-w C-e C-w C-y M-y", "y|"}, // the cut before
		{"x|", "M-y", "x|"},
		{"a|b", "M-return", "a\n|b"},
		{"foo.bar|", "M-backspace", "foo.|"},
	} {
		if got := typed(&Editor{}, c.in, strings.Fields(c.keys)...); got != c.want {
			t.Errorf("%q with %s: got %q, want %q", c.in, c.keys, got, c.want)
		}
	}
}

func TestPaste(t *testing.T) {
	e := &Editor{}
	if got := e.Paste("a\r\nb"); got != "a\nb" {
		t.Errorf("short: %q", got)
	}
	long := strings.Repeat("x\n", 20)
	p := e.Paste(long)
	if p != "[Pasted text #1 +20 lines]" || e.Full("ż "+p+" [Pasted text #9]") != "ż "+long+" [Pasted text #9]" {
		t.Errorf("long: %q", p)
	}
	if got := typed(e, "ż "+p+"|!", "backspace"); got != "ż |!" {
		t.Errorf("backspace: %q", got)
	}
	if got := typed(e, "[Pasted text #9]|", "backspace"); got != "[Pasted text #9]|" {
		t.Errorf("not ours: %q", got)
	}
}
