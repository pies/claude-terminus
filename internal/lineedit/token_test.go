package lineedit

import "testing"

func TestToken(t *testing.T) {
	for _, c := range []struct {
		before, word string
		start        int
		ok           bool
	}{
		{"/", "/", 0, true},
		{"/comp", "/comp", 0, true},
		{"/compact now", "", 0, false},
		{"see /tmp", "", 0, false},
		{"one\n/tmp", "", 0, false},
		{"@", "@", 0, true},
		{"żółć @src/ma", "@src/ma", 5, true},
		{"one\n@x", "@x", 4, true},
		{"me@example", "", 0, false},
		{`see @"my fi`, `@"my fi`, 4, true},
		{`see @"my file" and`, "", 0, false},
		{"", "", 0, false},
	} {
		start, word, ok := Token(c.before)
		if start != c.start || word != c.word || ok != c.ok {
			t.Errorf("%q: %d %q %v", c.before, start, word, ok)
		}
	}
	if Mention("a/b.go") != "@a/b.go" || Mention("my file") != `@"my file"` {
		t.Error("Mention")
	}
}
