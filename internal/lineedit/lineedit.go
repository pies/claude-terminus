// Package lineedit has the line editing keys of Claude Code's prompt, without the widget.
package lineedit

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

const (
	pasteChars = 800 // longer pastes show as "[Pasted text #1 +20 lines]"
	pasteLines = 2
	maxKills   = 10
)

var placeholder = regexp.MustCompile(`\[Pasted text #(\d+)(?: \+\d+ lines)?\]`)

// Edit replaces the characters From..To with Text and puts the cursor at Cursor.
type Edit struct {
	From, To int
	Text     string
	Cursor   int
}

// Editor is what the keys remember between them.
type Editor struct {
	kills   []string // cut with Ctrl+U/K/W, newest last
	killing bool     // the last key cut too: the next cut adds to it
	yanked  bool     // the last key put a cut back, for Alt+Y
	yankAt  int
	yankI   int
	pastes  map[string]string
}

// Paste is the text to insert for a paste: itself, or a placeholder if it is long.
func (e *Editor) Paste(text string) string {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	lines := strings.Count(text, "\n")
	if len([]rune(text)) <= pasteChars && lines <= pasteLines {
		return text
	}
	if e.pastes == nil {
		e.pastes = map[string]string{}
	}
	n := strconv.Itoa(len(e.pastes) + 1)
	e.pastes[n] = text
	s := "[Pasted text #" + n
	if lines > 0 {
		s += " +" + strconv.Itoa(lines) + " lines"
	}
	return s + "]"
}

// Full is the text with what was pasted in place of its placeholders.
func (e *Editor) Full(text string) string {
	return placeholder.ReplaceAllStringFunc(text, func(m string) string {
		if p, ok := e.pastes[placeholder.FindStringSubmatch(m)[1]]; ok {
			return p
		}
		return m
	})
}

// Key handles a key: its GDK name in lower case ("a", "backspace", "return"), with Ctrl or
// Alt or neither. Positions are in characters. ok is false if the key means nothing here.
func (e *Editor) Key(text string, cursor int, key string, ctrl, alt bool) (ed Edit, ok bool) {
	killing, yanked := e.killing, e.yanked
	e.killing, e.yanked = false, false
	t := []rune(text)
	cursor = min(max(cursor, 0), len(t))
	move := func(to int) (Edit, bool) { return Edit{cursor, cursor, "", to}, true }
	insert := func(s string) (Edit, bool) { return Edit{cursor, cursor, s, cursor + len([]rune(s))}, true }
	remove := func(a, b int) (Edit, bool) { return Edit{a, b, "", a}, true }
	start, end := lineStart(t, cursor), lineEnd(t, cursor)

	switch {
	case ctrl == alt: // neither (or both)
		if key == "backspace" && !ctrl { // a placeholder goes as a whole
			before := string(t[:cursor])
			all := placeholder.FindAllStringSubmatchIndex(before, -1)
			if n := len(all); n > 0 && all[n-1][1] == len(before) {
				m := all[n-1]
				if _, known := e.pastes[before[m[2]:m[3]]]; known {
					return remove(len([]rune(before[:m[0]])), cursor)
				}
			}
		}
		return Edit{}, false
	case ctrl:
		switch key {
		case "j":
			return insert("\n")
		case "a":
			return move(start)
		case "e":
			return move(end)
		case "b":
			return move(max(0, cursor-1))
		case "f":
			return move(min(len(t), cursor+1))
		case "h":
			return remove(max(0, cursor-1), cursor)
		case "d":
			return remove(cursor, min(len(t), cursor+1))
		case "u":
			return e.kill(t, start, cursor, true, killing)
		case "k":
			if end == cursor {
				end = min(len(t), end+1) // at the end of a line: the line break
			}
			return e.kill(t, cursor, end, false, killing)
		case "w":
			i := cursor
			for i > 0 && unicode.IsSpace(t[i-1]) {
				i--
			}
			for i > 0 && !unicode.IsSpace(t[i-1]) {
				i--
			}
			return e.kill(t, i, cursor, true, killing)
		case "y":
			if len(e.kills) == 0 {
				return move(cursor)
			}
			e.yanked, e.yankAt, e.yankI = true, cursor, len(e.kills)-1
			return insert(e.kills[e.yankI])
		}
	case alt:
		switch key {
		case "return", "kp_enter":
			return insert("\n")
		case "b":
			return move(wordStart(t, cursor))
		case "f":
			return move(wordEnd(t, cursor))
		case "d":
			return e.kill(t, cursor, wordEnd(t, cursor), false, killing)
		case "backspace":
			return e.kill(t, wordStart(t, cursor), cursor, true, killing)
		case "y": // the cut before, in place of the one just put back
			if !yanked || e.yankAt > cursor {
				return move(cursor)
			}
			e.yanked = true
			e.yankI = (e.yankI - 1 + len(e.kills)) % len(e.kills)
			s := e.kills[e.yankI]
			return Edit{e.yankAt, cursor, s, e.yankAt + len([]rune(s))}, true
		}
	}
	return Edit{}, false
}

func (e *Editor) kill(t []rune, a, b int, back, more bool) (Edit, bool) {
	e.killing = true
	if s := string(t[a:b]); s != "" {
		if n := len(e.kills); more && n > 0 {
			if back {
				e.kills[n-1] = s + e.kills[n-1]
			} else {
				e.kills[n-1] += s
			}
		} else {
			e.kills = append(e.kills, s)
			if len(e.kills) > maxKills {
				e.kills = slices.Delete(e.kills, 0, 1)
			}
		}
	}
	return Edit{a, b, "", a}, true
}

func lineStart(t []rune, i int) int {
	for i > 0 && t[i-1] != '\n' {
		i--
	}
	return i
}

func lineEnd(t []rune, i int) int {
	for i < len(t) && t[i] != '\n' {
		i++
	}
	return i
}

func inWord(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || r == '_'
}

func wordEnd(t []rune, i int) int {
	for i < len(t) && !inWord(t[i]) {
		i++
	}
	for i < len(t) && inWord(t[i]) {
		i++
	}
	return i
}

func wordStart(t []rune, i int) int {
	for i > 0 && !inWord(t[i-1]) {
		i--
	}
	for i > 0 && inWord(t[i-1]) {
		i--
	}
	return i
}
