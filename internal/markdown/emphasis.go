package markdown

import (
	"regexp"
	"unicode/utf8"
)

// Span is styled text in a prompt, in letters (not bytes) from the start, with its marks:
// `code`, *bold* or _underline_.
type Span struct {
	Kind       string // "code", "bold" or "underline"
	From, To   int    // with the marks
	MarkLength int
}

var (
	tickRE     = regexp.MustCompile("`[^`\n]+`")
	starRE     = regexp.MustCompile(`(?:^|[^\w*])(\*[^\s*](?:[^*\n]*[^\s*])?\*)(?:$|[^\w*])`)
	lineRE     = regexp.MustCompile(`(?:^|[^\w])(_[^\s_](?:[^_\n]*[^\s_])?_)(?:$|[^\w])`)
	notCodeTxt = func(text string, code [][]int) string { // code hidden from the others
		b := []byte(text)
		for _, c := range code {
			for i := c[0]; i < c[1]; i++ {
				b[i] = ' '
			}
		}
		return string(b)
	}
)

// Emphasis finds the styled parts of a prompt, as a chat shows them.
func Emphasis(text string) (out []Span) {
	letters := func(at int) int { return utf8.RuneCountInString(text[:at]) }
	code := tickRE.FindAllStringIndex(text, -1)
	for _, c := range code {
		out = append(out, Span{"code", letters(c[0]), letters(c[1]), 1})
	}
	rest := notCodeTxt(text, code)
	for kind, re := range map[string]*regexp.Regexp{"bold": starRE, "underline": lineRE} {
		// A match may share the character that ends it with the next one: look again from
		// the end of each.
		for at := 0; at < len(rest); {
			m := re.FindStringSubmatchIndex(rest[at:])
			if m == nil {
				break
			}
			out = append(out, Span{kind, letters(at + m[2]), letters(at + m[3]), 1})
			at += m[3]
		}
	}
	return out
}
