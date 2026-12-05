// Package markdown turns Claude's markdown into blocks with Pango markup.
package markdown

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"claude-terminus/internal/paths"
)

type Kind int

const (
	Text  Kind = iota // a paragraph or a list
	Code              // a code block
	Table             // Rows, the first one a heading if Head
)

// Block is a piece of a text that gets a widget of its own.
type Block struct {
	Kind   Kind
	Markup string
	Plain  string
	Rows   [][]string // markup
	Head   bool
}

// Equal says whether two blocks look the same.
func (b Block) Equal(o Block) bool {
	if b.Kind != o.Kind || b.Markup != o.Markup || b.Head != o.Head || len(b.Rows) != len(o.Rows) {
		return false
	}
	for i, r := range b.Rows {
		if strings.Join(r, "\x00") != strings.Join(o.Rows[i], "\x00") {
			return false
		}
	}
	return true
}

var escaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;")

// Escape is text as markup. Control characters, which Pango refuses, are left out.
func Escape(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 && r != '\n' && r != '\t' || r == 0x7f || r == 0xfffe || r == 0xffff {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, "�"))
	return escaper.Replace(s)
}

// FileURI is a link to a file, with the line to show.
func FileURI(path string, line int) string {
	u := url.URL{Scheme: "file", Path: path}
	if line > 0 {
		u.Fragment = "L" + strconv.Itoa(line)
	}
	return u.String()
}

// ParseFileURI is the opposite.
func ParseFileURI(uri string) (path string, line int) {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" {
		return "", 0
	}
	if n, ok := strings.CutPrefix(u.Fragment, "L"); ok {
		line, _ = strconv.Atoi(n)
	}
	return u.Path, line
}

func fileLink(path, markup string, line int) string {
	// (A tooltip is markup too, so the path is escaped twice.)
	return fmt.Sprintf(`<a href="%s" title="%s">%s</a>`, Escape(FileURI(path, line)), Escape(Escape(path)), markup)
}

// WithPaths is markup for a text, with the existing files and folders it names as links.
func WithPaths(text, cwd string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		var out strings.Builder
		at := 0
		for _, l := range paths.Scan(line, cwd) {
			name := line[l.Start:l.End]
			out.WriteString(Escape(line[at:l.Start]))
			out.WriteString(fileLink(l.Path, Escape(name), paths.Line(name)))
			at = l.End
		}
		out.WriteString(Escape(line[at:]))
		lines[i] = out.String()
	}
	return strings.Join(lines, "\n")
}

var (
	linkRE    = regexp.MustCompile(`\[([^\]]+)\]\(([^)\s]+)\)`)
	webRE     = regexp.MustCompile(`https?://[^\s<>()"'\x{e000}]*[^\s<>()"'.,;:!?\x{e000}]`)
	boldRE    = regexp.MustCompile(`\*\*(.+?)\*\*`)
	bold2RE   = regexp.MustCompile(`(^|[^\w])__(.+?)__($|[\s,;:!?)]|\.(?:\s|$))`)
	italicRE  = regexp.MustCompile(`(^|[^\w*])\*([^\s*](?:[^*]*[^\s*])?)\*($|[^\w*])`)
	strikeRE  = regexp.MustCompile(`~~([^~]+)~~`)
	keptRE    = regexp.MustCompile("(\\d+)")
	sectionRE = regexp.MustCompile(`#[^L].*$|#L\D.*$|#$`)
	headRE    = regexp.MustCompile(`^(#{1,6})\s+(.*)$`)
	itemRE    = regexp.MustCompile(`^(\s*)[-*+]\s+(.*)$`)
	checkRE   = regexp.MustCompile(`^\[([ xX])\]\s+(.*)$`)
	quoteRE   = regexp.MustCompile(`^>\s?(.*)$`)
	ruleRE    = regexp.MustCompile(`^\s*(---+|\*\*\*+|___+)\s*$`)
	fenceRE   = regexp.MustCompile("^\\s*(```+|~~~+)")
	cellRE    = regexp.MustCompile(`^:?-{2,}:?$`)
)

// Inline is markup for a line's code, bold, italics and links.
func Inline(text, cwd string) string {
	var kept []string // finished markup, out of the way of the rest
	keep := func(s string) string {
		kept = append(kept, s)
		return fmt.Sprintf("%d", len(kept)-1)
	}
	text = strings.Map(func(r rune) rune {
		if r == 0xe000 || r == 0xe001 {
			return -1
		}
		return r
	}, text)
	parts := strings.Split(text, "`")
	var line strings.Builder
	for i, part := range parts {
		if i%2 == 1 && i < len(parts)-1 {
			const pad = `<span size="45%"> </span>` // a narrow space each side, inside the shading
			code := `<span background="#808080" bgalpha="22%">` + pad + WithPaths(part, cwd) + pad + `</span>`
			if cmd, ok := shellCommand(part); ok {
				code = promptLink(cmd, `<span background="#808080" bgalpha="22%">`+pad+Escape(part)+pad+`</span>`)
			}
			line.WriteString(keep(code))
			continue
		}
		if i%2 == 1 {
			line.WriteString("`") // it has no partner
		}
		line.WriteString(part)
	}
	s := linkRE.ReplaceAllStringFunc(line.String(), func(m string) string {
		g := linkRE.FindStringSubmatch(m)
		name, to := boldRE.ReplaceAllString(Escape(g[1]), "<b>$1</b>"), g[2]
		if strings.HasPrefix(to, "http://") || strings.HasPrefix(to, "https://") {
			return keep(`<a href="` + Escape(to) + `">` + name + `</a>`)
		}
		to = strings.ReplaceAll(sectionRE.ReplaceAllString(to, ""), "%20", " ")
		if l := paths.Scan(to, cwd); len(l) > 0 && l[0].Start == 0 {
			return keep(fileLink(l[0].Path, name, paths.Line(to)))
		}
		return m
	})
	s = webRE.ReplaceAllStringFunc(s, func(m string) string {
		// "**https://x.y**": the stars are not part of it.
		end := strings.TrimRight(m, "*_`")
		return keep(`<a href="`+Escape(end)+`">`+Escape(end)+`</a>`) + m[len(end):]
	})
	var out strings.Builder
	at := 0
	for _, l := range paths.Scan(s, cwd) {
		name := s[l.Start:l.End]
		if strings.ContainsAny(name, "") {
			continue
		}
		out.WriteString(s[at:l.Start] + keep(fileLink(l.Path, Escape(name), paths.Line(name))))
		at = l.End
	}
	s = Escape(out.String() + s[at:])
	s = boldRE.ReplaceAllString(s, "<b>$1</b>")
	for range 2 { // neighbours share the space between them
		s = bold2RE.ReplaceAllString(s, "$1<b>$2</b>$3")
		s = italicRE.ReplaceAllString(s, "$1<i>$2</i>$3")
	}
	s = strikeRE.ReplaceAllString(s, "<s>$1</s>")
	for range 2 { // code may be inside a link's name
		s = keptRE.ReplaceAllStringFunc(s, func(m string) string {
			n, _ := strconv.Atoi(keptRE.FindStringSubmatch(m)[1])
			return kept[n]
		})
	}
	return s
}

func lineMarkup(line, cwd string) string {
	if m := headRE.FindStringSubmatch(line); m != nil {
		size := "large"
		if len(m[1]) == 1 {
			size = "x-large"
		}
		return `<span size="` + size + `" weight="bold">` + Inline(m[2], cwd) + `</span>`
	}
	if ruleRE.MatchString(line) {
		return `<span alpha="40%">────────</span>`
	}
	if m := itemRE.FindStringSubmatch(line); m != nil {
		mark := "•"
		if c := checkRE.FindStringSubmatch(m[2]); c != nil {
			mark, m[2] = "☐", c[2]
			if c[1] != " " {
				mark = "☑"
			}
		}
		return m[1] + "  " + mark + " " + Inline(m[2], cwd)
	}
	if m := quoteRE.FindStringSubmatch(line); m != nil {
		return `<span alpha="75%"><i>` + Inline(m[1], cwd) + `</i></span>`
	}
	return Inline(line, cwd)
}

func table(lines []string, cwd string) Block {
	b := Block{Kind: Table}
	for i, l := range lines {
		l = strings.TrimSpace(l)
		l = strings.TrimSuffix(strings.TrimPrefix(l, "|"), "|")
		cells := strings.Split(strings.ReplaceAll(l, `\|`, "\x01"), "|")
		rule := i == 1
		for j, c := range cells {
			cells[j] = strings.ReplaceAll(strings.TrimSpace(c), "\x01", "|")
			rule = rule && (cells[j] == "" || cellRE.MatchString(cells[j]))
		}
		if rule {
			b.Head = true
			continue
		}
		for j, c := range cells {
			cells[j] = Inline(c, cwd)
		}
		b.Rows = append(b.Rows, cells)
	}
	if b.Head {
		for j, c := range b.Rows[0] {
			b.Rows[0][j] = "<b>" + c + "</b>"
		}
	}
	return b
}

// Render splits a text into blocks. An unfinished one (it may be streaming in) is fine.
func Render(text, cwd string) []Block {
	var blocks []Block
	var para, rows, code []string
	flush := func() {
		if len(para) > 0 {
			var out []string
			for _, l := range para {
				out = append(out, lineMarkup(l, cwd))
			}
			blocks = append(blocks, Block{Kind: Text, Markup: strings.Join(out, "\n"), Plain: strings.Join(para, "\n")})
			para = nil
		}
		if len(rows) > 0 {
			blocks = append(blocks, table(rows, cwd))
			rows = nil
		}
	}
	flushCode := func() {
		if s := strings.Join(code, "\n"); s != "" {
			lines := make([]string, len(code))
			for i, l := range code {
				if cmd, ok := shellCommand(l); ok {
					lines[i] = promptLink(cmd, Escape(l))
				} else {
					lines[i] = WithPaths(l, cwd)
				}
			}
			blocks = append(blocks, Block{Kind: Code, Markup: strings.Join(lines, "\n"), Plain: s})
		}
		code = nil
	}
	fence := ""
	for line := range strings.SplitSeq(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		m := fenceRE.FindStringSubmatch(line)
		switch {
		case fence != "":
			if m != nil && strings.HasPrefix(m[1], fence) && strings.TrimSpace(line) == m[1] {
				fence = ""
				flushCode()
			} else {
				code = append(code, line)
			}
		case m != nil:
			flush()
			fence = m[1]
		case strings.HasPrefix(strings.TrimSpace(line), "|"):
			if len(rows) == 0 {
				flush()
			}
			rows = append(rows, line)
		case strings.TrimSpace(line) == "":
			flush()
		default:
			if len(rows) > 0 {
				flush()
			}
			para = append(para, line)
		}
	}
	flush()
	flushCode()
	return blocks
}

var fullRE = regexp.MustCompile("(?m)^\\s*(#{1,6} |[-*+] |\\d+[.)] |```|\\|)")

// IsFullAnswer tells an answer (headings, lists, code, tables or several paragraphs) from a
// short status line ("Running the tests").
func IsFullAnswer(text string) bool {
	text = strings.TrimSpace(text)
	return fullRE.MatchString(text) || strings.Contains(text, "\n\n") || len([]rune(text)) > 280
}

var startRE = regexp.MustCompile("^\\s*(#{1,6} |[-*+] |\\d+[.)] )")

// Finished is the part of a text streaming in that can be shown: whole paragraphs, list
// items, tables and code blocks.
func Finished(text string) string {
	end, at, fence, table := 0, 0, "", false
	for line := range strings.SplitAfterSeq(text, "\n") {
		next, whole := at+len(line), strings.HasSuffix(line, "\n")
		line = strings.TrimRight(line, "\r\n")
		m := fenceRE.FindStringSubmatch(line)
		row := strings.HasPrefix(strings.TrimSpace(line), "|")
		switch {
		case fence != "":
			if whole && m != nil && strings.HasPrefix(m[1], fence) && strings.TrimSpace(line) == m[1] {
				fence, end = "", next
			}
		case !whole && !startRE.MatchString(line): // it may become anything
		case m != nil:
			fence, end = m[1], at
		case strings.TrimSpace(line) == "":
			end = next
		case startRE.MatchString(line) || row != table: // what was before it is done
			end = at
		}
		table = row && fence == ""
		at = next
	}
	return strings.TrimRight(text[:end], " \r\n")
}

// PlainStart is the start of a Markdown text, without the marks, at most n characters long.
func PlainStart(text string, n int) string {
	var words []string
	code := false
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "```") {
			code = !code
			continue
		}
		line = strings.TrimLeft(line, "#>-*+ ")
		if line != "" && !code && !strings.HasPrefix(line, "|") {
			words = append(words, strings.Fields(strings.NewReplacer("**", "", "`", "", "__", "").Replace(line))...)
		}
	}
	out := strings.Join(words, " ")
	if r := []rune(out); len(r) > n {
		out = strings.TrimSpace(string(r[:n-1])) + "…"
	}
	return out
}

// PromptScheme starts the links that put a ! command into the prompt.
const PromptScheme = "x-prompt:"

// shellCommand is a ! command such as "! git status" that Claude gives for the user to run, with
// its "!".
func shellCommand(text string) (string, bool) {
	text = strings.TrimSpace(text)
	rest, ok := strings.CutPrefix(text, "!")
	if !ok || strings.TrimSpace(rest) == "" || strings.HasPrefix(rest, "=") || strings.Contains(text, "\n") {
		return "", false
	}
	return "! " + strings.TrimSpace(rest), true
}

func promptLink(cmd, markup string) string {
	return `<a href="` + Escape(PromptScheme+url.PathEscape(cmd)) + `" title="Put into the prompt">` + markup + `</a>`
}

// PromptCommand is the ! command of a link made by promptLink.
func PromptCommand(uri string) (string, bool) {
	rest, ok := strings.CutPrefix(uri, PromptScheme)
	if !ok {
		return "", false
	}
	cmd, err := url.PathUnescape(rest)
	return cmd, err == nil
}
