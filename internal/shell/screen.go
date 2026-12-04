// Package shell runs the prompt's ! commands and keeps their output as plain text.
package shell

import (
	"strings"
	"unicode/utf8"
)

const maxLines = 10_000 // of output that are kept

// Screen turns what a command writes to its terminal into lines of text. It follows what
// progress bars do (going back in the line or some lines up), and leaves colours out.
type Screen struct {
	lines    [][]rune
	row, col int
	part     []byte // the start of a character cut off by the end of a write
	esc      escape
	args     []byte
}

type escape int

const (
	none escape = iota
	started
	charset // one more character
	csi
	osc    // up to BEL or ESC \
	oscEnd // ESC in it
)

// Write takes the next part of the output.
func (s *Screen) Write(b []byte) (int, error) {
	n := len(b)
	b = append(s.part, b...)
	s.part = nil
	for len(b) > 0 {
		if !utf8.FullRune(b) {
			s.part = append([]byte(nil), b...)
			break
		}
		r, size := utf8.DecodeRune(b)
		b = b[size:]
		s.put(r)
	}
	return n, nil
}

func (s *Screen) put(r rune) {
	switch s.esc {
	case started:
		switch r {
		case '[':
			s.esc, s.args = csi, nil
		case ']', 'P', '_', '^', 'X':
			s.esc = osc
		case '(', ')', '*', '+', '#', '%', ' ':
			s.esc = charset
		default:
			s.esc = none
		}
		return
	case charset:
		s.esc = none
		return
	case osc:
		if r == 7 {
			s.esc = none
		} else if r == 27 {
			s.esc = oscEnd
		}
		return
	case oscEnd:
		s.esc = none
		return
	case csi:
		if r >= 0x40 && r <= 0x7e {
			s.esc = none
			s.control(r)
		} else if r < 0x80 && len(s.args) < 64 {
			s.args = append(s.args, byte(r))
		}
		return
	}
	switch {
	case r == 27:
		s.esc = started
	case r == '\n':
		s.row++
		s.col = 0
		s.line()
	case r == '\r':
		s.col = 0
	case r == '\b':
		s.col = max(0, s.col-1)
	case r == '\t':
		for next := s.col/8*8 + 8; s.col < next; {
			s.char(' ')
		}
	case r >= ' ' && r != 0x7f && (r < 0x80 || r >= 0xa0):
		s.char(r)
	}
}

// line makes sure that the current line is there.
func (s *Screen) line() *[]rune {
	for len(s.lines) <= s.row {
		s.lines = append(s.lines, nil)
	}
	if drop := len(s.lines) - maxLines; drop > 0 {
		s.lines = s.lines[drop:]
		s.row = max(0, s.row-drop)
	}
	return &s.lines[s.row]
}

func (s *Screen) char(r rune) {
	l := s.line()
	for len(*l) < s.col {
		*l = append(*l, ' ')
	}
	if s.col < len(*l) {
		(*l)[s.col] = r
	} else {
		*l = append(*l, r)
	}
	s.col++
}

// arg is the i-th number of a control sequence.
func (s *Screen) arg(i, unset int) int {
	parts := strings.Split(string(s.args), ";")
	if i >= len(parts) || parts[i] == "" {
		return unset
	}
	n := 0
	for _, c := range parts[i] {
		if c < '0' || c > '9' {
			return unset
		}
		n = min(n*10+int(c-'0'), 9999)
	}
	return n
}

func (s *Screen) control(r rune) {
	n := max(1, s.arg(0, 1))
	switch r {
	case 'A', 'F':
		s.row = max(0, s.row-n)
	case 'B', 'E':
		s.row = min(max(0, len(s.lines)-1), s.row+n)
	case 'C':
		s.col = min(Columns, s.col+n)
	case 'D':
		s.col = max(0, s.col-n)
	case 'G':
		s.col = min(Columns, n-1)
	case 'K':
		l := s.line()
		switch s.arg(0, 0) {
		case 0:
			*l = (*l)[:min(s.col, len(*l))]
		case 1:
			for i := range min(s.col+1, len(*l)) {
				(*l)[i] = ' '
			}
		case 2:
			*l = nil
		}
	case 'J':
		if s.arg(0, 0) == 0 {
			l := s.line()
			*l = (*l)[:min(s.col, len(*l))]
			s.lines = s.lines[:s.row+1]
		} else { // the whole screen: start again
			s.lines, s.row, s.col = nil, 0, 0
		}
	}
	if r == 'E' || r == 'F' {
		s.col = 0
	}
}

// Text is the output so far; with last > 0, only that many lines from its end.
func (s *Screen) Text(last int) string {
	lines := s.lines
	for len(lines) > 0 && strings.TrimSpace(string(lines[len(lines)-1])) == "" {
		lines = lines[:len(lines)-1]
	}
	if last > 0 {
		lines = lines[max(0, len(lines)-last):]
	}
	var b strings.Builder
	for i, l := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(strings.TrimRight(string(l), " "))
	}
	if last > 0 {
		return b.String()
	}
	return strings.Trim(b.String(), "\n")
}
