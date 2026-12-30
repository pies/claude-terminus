package todo

import (
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Claude writes the list, or its changes, nearly always as it was told. What it writes otherwise is
// read as what it means, and what means nothing is left out: the rest of the answer still counts.

// badAnswer is an answer that can't be used as a whole. The next update asks again, so the user
// hears of it only when it goes on (see badAnswers).
type badAnswer struct{ error }

func unusable(format string, args ...any) error { return badAnswer{fmt.Errorf(format, args...)} }

// badAnswers in a row are kept quiet.
const badAnswers = 3

var (
	lineNumber = regexp.MustCompile(`^\s*L\d+\s*[:.)]?\s+([-+*•].*)$`)
	marker     = regexp.MustCompile(`^(?:([-+*•·‣◦–—−‐‑])\s*|\d{1,2}[.)]\s+|#{1,6}\s+)`)
	digits     = regexp.MustCompile(`^[-+−–]\d`)
	checkbox   = regexp.MustCompile(`^\[([ xX✓]?)\]\s+`)
	idAtEnd    = regexp.MustCompile(`\s\^[a-z0-9]{4,8}$`)
	onlyID     = regexp.MustCompile(`^\^[a-z0-9]{4,8}$`)
)

// plainLine has plain spaces for tabs and all the other kinds, and nothing that can't be seen.
func plainLine(line string) string {
	line = strings.Map(func(r rune) rune {
		switch {
		case r == '\t' || r == ' ':
			return r
		case unicode.IsSpace(r):
			return ' '
		case r == '\u200b' || r == '\u200e' || r == '\u200f' || r == '\u2060' || r == '\ufeff' || unicode.IsControl(r):
			return -1
		}
		return r
	}, line)
	return tidy(line)
}

// readItem reads a line as an item: with another bullet, a checkbox, more spaces, none, or its number
// in the message. Not ok: it is none, or an empty one; marked says whether it began as one.
func readItem(line string) (item string, marked, ok bool) {
	line = plainLine(line)
	if m := lineNumber.FindStringSubmatch(line); m != nil {
		line = m[1]
	}
	text := strings.TrimLeft(line, " ")
	indent := line[:len(line)-len(text)]
	mark := "-"
	if m := marker.FindStringSubmatch(text); m != nil && !digits.MatchString(text) && !strings.HasPrefix(text, "**") {
		if m[1] == "+" {
			mark = "+"
		}
		marked, text = true, text[len(m[0]):]
		if m := checkbox.FindStringSubmatch(text + " "); m != nil {
			if strings.TrimSpace(m[1]) != "" {
				mark = "+"
			}
			text = strings.TrimSpace((text + " ")[len(m[0]):])
		}
	}
	if !marked && !idAtEnd.MatchString(text) { // with an ID it is one of the user's, whatever is before it
		return "", false, false
	}
	if text == "" || onlyID.MatchString(text) {
		return "", marked, false
	}
	item = indent + mark + " " + text
	return item, marked, lineRE.MatchString(item)
}

// more adds to an item what Claude wrote on the next line.
func more(item, text string) string {
	m := lineRE.FindStringSubmatch(item)
	return m[1] + m[2] + " " + m[3] + " " + strings.TrimSpace(plainLine(text)) + idTail(m[4])
}

func ignored(line string) {
	slog.Warn("To Do: a line of Claude's answer means nothing and was left out", "line", fmt.Sprintf("%.80q", line))
}

// readFile makes a list that Claude wrote one of items only.
func readFile(text string) []string {
	var out []string
	last := -1 // the item above
	for _, l := range lines(text) {
		item, marked, ok := readItem(l)
		switch {
		case ok:
			last = len(out)
			out = append(out, item)
		case strings.TrimSpace(plainLine(l)) == "":
			last = -1
			out = append(out, "")
		case !marked && last >= 0 && strings.HasPrefix(plainLine(l), " "): // the item's text goes on
			out[last] = more(out[last], l)
		default:
			ignored(l)
		}
	}
	return out
}

var (
	editRE  = regexp.MustCompile(`^\s*(?:[-*•]\s+)?L(\d+)\s*:?\s*(?:([=+])\s?(.*)|[xX](?:\s.*)?)$`)
	bareRE  = regexp.MustCompile(`^\s*L(\d+)\s*:?\s( *[-+*•] .*)$`)
	rangeRE = regexp.MustCompile(`^\s*L(\d+)(?:\s*[-–—]\s*L|[-–—])(\d+)\s*:?\s*[xX]$`)
	goesRE  = regexp.MustCompile(`^[-+\s]*[xX]$`)
	startRE = regexp.MustCompile(`^[\s*•-]*L\d`)
)

// change is one of the changes in Claude's answer: line n gets a text (=), goes (x), or gets one after it (+).
type change struct {
	n    int
	do   string
	text string
}

// readChange reads one line of the changes to a list of this many lines; none if it means nothing.
func readChange(line string, most int) (out []change) {
	line = plainLine(line)
	if m := rangeRE.FindStringSubmatch(line); m != nil { // "L3-L5 x"
		from, _ := strconv.Atoi(m[1])
		to, _ := strconv.Atoi(m[2])
		if from < 1 || to > most {
			return nil
		}
		for n := from; n <= to; n++ {
			out = append(out, change{n, "x", ""})
		}
		return out
	}
	m := editRE.FindStringSubmatch(line)
	if m == nil { // "L12 - text": it says what the line is now
		if m = bareRE.FindStringSubmatch(line); m == nil {
			return nil
		}
		m = []string{m[0], m[1], "=", m[2]}
	}
	n, err := strconv.Atoi(m[1])
	do, text := m[2], m[3]
	if do == "+" && n > most {
		n = most // a new one isn't lost
	}
	if err != nil || n > most || n == 0 && do != "+" {
		return nil
	}
	if do == "" {
		return []change{{n, "x", ""}}
	}
	if goesRE.MatchString(text) { // "L12 = - x" is "L12 x"
		if do == "+" {
			return nil
		}
		return []change{{n, "x", ""}}
	}
	item, _, ok := readItem(text)
	if !ok && !goesOn(text) { // "L12 = text": without its dash
		item, _, ok = readItem(text[:len(text)-len(strings.TrimLeft(text, " "))] + "- " + strings.TrimLeft(text, " "))
	}
	if !ok {
		return nil // an empty one: the line stays as it is
	}
	return []change{{n, do, item}}
}

// goesOn: it has a bullet, but nothing after it.
func goesOn(text string) bool {
	_, marked, _ := readItem(text)
	return marked || strings.TrimSpace(text) == "" || onlyID.MatchString(strings.TrimSpace(text))
}
