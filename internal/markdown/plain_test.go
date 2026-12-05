package markdown

import (
	"strings"
	"testing"
)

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

func TestShellCommandLinks(t *testing.T) {
	m := Inline("Run `! sudo apt install foo` here, not `!=` or `x`.", "/")
	if !strings.Contains(m, `href="x-prompt:%21%20sudo%20apt%20install%20foo"`) || strings.Count(m, "x-prompt:") != 1 {
		t.Errorf("Inline: %s", m)
	}
	if cmd, ok := PromptCommand("x-prompt:%21%20sudo%20apt%20install%20foo"); !ok || cmd != "! sudo apt install foo" {
		t.Errorf("PromptCommand = %q, %v", cmd, ok)
	}
	blocks := Render("```\n!git status\necho hi\n```", "/")
	if len(blocks) != 1 || strings.Count(blocks[0].Markup, "x-prompt:") != 1 {
		t.Errorf("Blocks: %+v", blocks)
	}
}
