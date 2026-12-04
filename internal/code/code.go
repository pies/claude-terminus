// Package code reads files to show and finds what to colour in them.
package code

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
)

const (
	maxSize     = 5_000_000 // larger files open in their own app
	maxColoured = 200_000
)

var (
	pictures  = []string{".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".bmp", ".avif", ".ico"}
	documents = []string{".md", ".markdown", ".mdown", ".mkd"}
	others    = []string{".html", ".htm", ".xhtml", ".svg"} // text, but their own app shows them better
)

func has(list []string, path string) bool {
	return slices.Contains(list, strings.ToLower(filepath.Ext(path)))
}

func IsPicture(path string) bool  { return has(pictures, path) }
func IsDocument(path string) bool { return has(documents, path) }

// Shown says whether a file can be shown as text.
func Shown(path string) bool {
	_, ok := Read(path)
	return ok && !has(others, path)
}

// Read is a file's text; false if it has none, or too much.
func Read(path string) (string, bool) {
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() > maxSize {
		return "", false
	}
	data, err := os.ReadFile(path)
	if err != nil || bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		return "", false
	}
	return strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(strings.TrimPrefix(string(data), "\ufeff")), true
}

// Colours by name, for light and dark windows: those of GitHub's themes.
var Colours = map[string][2]string{
	"comment": {"#6e7781", "#8b949e"}, "keyword": {"#cf222e", "#ff7b72"},
	"string": {"#0a3069", "#a5d6ff"}, "number": {"#0550ae", "#79c0ff"},
	"name": {"#8250df", "#d2a8ff"}, "tag": {"#116329", "#7ee787"},
	"add": {"#116329", "#7ee787"}, "del": {"#cf222e", "#ff7b72"},
}

// Span is a part of a text with a colour, in characters.
type Span struct {
	From, To int
	Colour   string
}

// Highlight finds the coloured parts of a file's text.
func Highlight(path, text string) []Span {
	if len(text) > maxColoured {
		return nil
	}
	lexer := lexers.Match(filepath.Base(path))
	if lexer == nil && strings.HasPrefix(text, "#!") {
		lexer = lexers.Analyse(text)
		if lexer == nil {
			lexer = lexers.Get("bash")
		}
	}
	if lexer == nil {
		return nil
	}
	tokens, err := chroma.Coalesce(lexer).Tokenise(&chroma.TokeniseOptions{State: "root"}, text)
	if err != nil {
		return nil
	}
	var out []Span
	at := 0
	for t := range tokens.Stdlib() {
		n := utf8.RuneCountInString(t.Value)
		if c := colour(t.Type); c != "" {
			if last := len(out) - 1; last >= 0 && out[last].To == at && out[last].Colour == c {
				out[last].To = at + n
			} else {
				out = append(out, Span{at, at + n, c})
			}
		}
		at += n
	}
	return out
}

func colour(t chroma.TokenType) string {
	switch {
	case t.InCategory(chroma.Comment):
		return "comment"
	case t.InCategory(chroma.Keyword), t == chroma.OperatorWord:
		return "keyword"
	case t.InSubCategory(chroma.LiteralString):
		return "string"
	case t.InSubCategory(chroma.LiteralNumber), t == chroma.NameConstant, t == chroma.KeywordConstant:
		return "number"
	case t == chroma.NameFunction, t == chroma.NameClass, t == chroma.NameDecorator, t == chroma.GenericHeading, t == chroma.GenericSubheading:
		return "name"
	case t == chroma.NameTag, t == chroma.NameAttribute:
		return "tag"
	case t == chroma.GenericInserted:
		return "add"
	case t == chroma.GenericDeleted:
		return "del"
	}
	return ""
}

// Find is where a search is in a text, in characters. Capitals count only if it has some.
func Find(text, search string, limit int) [][2]int {
	if search == "" {
		return nil
	}
	if search == strings.ToLower(search) {
		if low := strings.ToLower(text); utf8.RuneCountInString(low) == utf8.RuneCountInString(text) {
			text = low
		}
	}
	var out [][2]int
	n, at := utf8.RuneCountInString(search), 0
	for len(out) < limit {
		i := strings.Index(text, search)
		if i < 0 {
			break
		}
		at += utf8.RuneCountInString(text[:i])
		out = append(out, [2]int{at, at + n})
		at += n
		text = text[i+len(search):]
	}
	return out
}
