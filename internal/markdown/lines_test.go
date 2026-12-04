package markdown

import "testing"

func TestJoinLines(t *testing.T) {
	for in, want := range map[string]string{
		"a\nb\n\nc\nd":                    "a b\n\nc d",
		"# T\ntext\nmore":                 "# T\ntext more",
		"- one\n  goes on\n- two":         "- one goes on\n- two",
		"  - sub\n    goes on":            "  - sub goes on",
		"a  \nb":                          "a  \nb",
		"```\na\nb\n```\nc\nd":            "```\na\nb\n```\nc d",
		"| a |\n| b |\ntext":              "| a |\n| b |\ntext",
		"text\n```\nx\n```":               "text\n```\nx\n```",
		"    code\n    more":              "    code\n    more",
		"one\n---\ntwo":                   "one\n---\ntwo",
		"1. first\n   goes on\n2. second": "1. first goes on\n2. second",
	} {
		if got := JoinLines(in); got != want {
			t.Errorf("%q: %q, not %q", in, got, want)
		}
	}
}
