package markdown

import (
	"regexp"
	"strings"
)

var (
	blockRE    = regexp.MustCompile(`^\s*([-*+]\s|\d+[.)]\s|#{1,6}\s|>|\||` + "```" + `|~~~|<|([-*_]\s*){3,}$)`)
	noTextRE   = regexp.MustCompile(`^\s*(#{1,6}\s|\||<|([-*_]\s*){3,}$)`)
	listItemRE = regexp.MustCompile(`^\s+([-*+]|\d+[.)])\s`)
)

// JoinLines puts each paragraph of a document on one line: a line break in it is only where
// the writer's editor wrapped.
func JoinLines(text string) string {
	var out []string
	fence, joins := false, false
	for line := range strings.SplitSeq(text, "\n") {
		start := strings.TrimSpace(line)
		mark := strings.HasPrefix(start, "```") || strings.HasPrefix(start, "~~~")
		if joins && start != "" && !fence && !blockRE.MatchString(line) {
			out[len(out)-1] += " " + start
		} else {
			out = append(out, line)
			// Not after a heading, a table row, a rule, HTML or an indented code block.
			indented := strings.HasPrefix(line, "    ") || strings.HasPrefix(line, "\t")
			joins = start != "" && !fence && !mark && (!indented && !noTextRE.MatchString(line) || listItemRE.MatchString(line))
		}
		if mark {
			fence, joins = !fence, false
		} else if strings.HasSuffix(line, "  ") {
			joins = false // a break that is meant
		}
	}
	return strings.Join(out, "\n")
}
