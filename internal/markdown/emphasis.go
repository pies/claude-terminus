package markdown

import (
	"regexp"
	"slices"
	"strings"
)

// Span is styled text in a message of the user's, in bytes from the start, with its marks:
// `code`, *bold* or _italic_, as a chat writes them.
type Span struct {
	Kind     string // "code", "bold" or "italic"
	From, To int    // with the marks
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

// Emphasis finds the styled parts of a message, as a chat shows them.
func Emphasis(text string) (out []Span) {
	code := tickRE.FindAllStringIndex(text, -1)
	for _, c := range code {
		out = append(out, Span{"code", c[0], c[1]})
	}
	rest := notCodeTxt(text, code)
	for kind, re := range map[string]*regexp.Regexp{"bold": starRE, "italic": lineRE} {
		// A match may share the character that ends it with the next one: look again from
		// the end of each.
		for at := 0; at < len(rest); {
			m := re.FindStringSubmatchIndex(rest[at:])
			if m == nil {
				break
			}
			out = append(out, Span{kind, at + m[2], at + m[3]})
			at += m[3]
		}
	}
	return out
}

// UserMarkup is markup for a message of the user's: `code`, *bold* and _italic_ as a chat shows
// them, without their marks, and the files and folders it names as links.
func UserMarkup(text, cwd string) string {
	spans := Emphasis(text)
	// the outer ones first: what is inside one is styled by itself
	slices.SortFunc(spans, func(a, b Span) int {
		if a.From != b.From {
			return a.From - b.From
		}
		return b.To - a.To
	})
	var out strings.Builder
	at := 0
	for _, s := range spans {
		if s.From < at {
			continue // inside or across one before
		}
		out.WriteString(WithPaths(text[at:s.From], cwd))
		inner := text[s.From+1 : s.To-1]
		switch s.Kind {
		case "code":
			const pad = `<span size="45%"> </span>`
			out.WriteString(`<span background="#808080" bgalpha="22%">` + pad + WithPaths(inner, cwd) + pad + `</span>`)
		case "bold":
			out.WriteString("<b>" + UserMarkup(inner, cwd) + "</b>")
		case "italic":
			out.WriteString("<i>" + UserMarkup(inner, cwd) + "</i>")
		}
		at = s.To
	}
	out.WriteString(WithPaths(text[at:], cwd))
	return out.String()
}
