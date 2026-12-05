package markdown

import "testing"

func TestPlainStart(t *testing.T) {
	for _, c := range []struct {
		text string
		n    int
		want string
	}{
		{"## Done\n\nThe **build** passed, see `x.go`.\n\n- one\n- two", 200, "Done The build passed, see x.go. one two"},
		{"Code:\n```go\nfmt.Println()\n```\n| a | b |\nEnd", 200, "Code: End"},
		{"abcdef ghij", 6, "abcde…"},
	} {
		if got := PlainStart(c.text, c.n); got != c.want {
			t.Errorf("PlainStart(%q) = %q, want %q", c.text, got, c.want)
		}
	}
}
