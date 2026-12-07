package ui

import (
	"unicode"
	"unicode/utf8"

	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"
)

// Text lined up with spaces, as Claude's tables in code blocks, needs every character one cell
// wide. A character the monospace font lacks ("→" in Ubuntu Sans Mono) comes from another font,
// at another width, and moves the rest of its line. monoCells spaces such characters to one
// cell, or two for wide ones (CJK, emoji), as a terminal shows them.

// monoShown measure again what they keep to cells, while they show, by widget.
var monoShown = map[uintptr]func(){}

// keepToCells calls measure when w shows, and when the font or its size changes.
func keepToCells(w gtk.Widgetter, measure func()) {
	id := glib.InternObject(w).Native()
	gtk.BaseWidget(w).ConnectMap(func() { monoShown[id] = measure; measure() })
	gtk.BaseWidget(w).ConnectUnmap(func() { delete(monoShown, id) })
}

// monoCells keeps a monospace label's characters to cells.
func monoCells(l *gtk.Label) {
	l.AddCSSClass("mono-cells")
	keepToCells(l, func() { l.SetAttributes(baseAttrs(l)) })
}

// realignMono measures again, as the font or its size changed.
func realignMono() {
	idle(func() {
		for _, measure := range monoShown {
			measure()
		}
	})
}

// cellWidth is a character's width and the one it should have, in Pango units.
type cellWidth struct{ has, want int }

// cellSpacing is, for each character of text that is not as wide as its cells in a widget's
// font, by its index (in characters or bytes, as asked), its width and the one it should have.
func cellSpacing(w gtk.Widgetter, text string, bytes bool) map[int]cellWidth {
	out := map[int]cellWidth{}
	cell := 0
	widths := map[rune]int{}
	n := 0
	for i, r := range text {
		at := n
		if bytes {
			at = i
		}
		n++
		if r < 0x80 || unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) || r == 0x200d || r == 0xfe0f {
			continue
		}
		if cell == 0 {
			cell, _ = gtk.BaseWidget(w).CreatePangoLayout("0").Size()
		}
		width, ok := widths[r]
		if !ok {
			width, _ = gtk.BaseWidget(w).CreatePangoLayout(string(r)).Size()
			widths[r] = width
		}
		want := cell
		if wide(r) {
			want = 2 * cell
		}
		if width != want {
			out[at] = cellWidth{width, want}
		}
	}
	return out
}

// baseAttrs are a label's own attributes: for a monospace one, the spacing that keeps its
// characters to cells; nil if it needs none.
func baseAttrs(l *gtk.Label) *pango.AttrList {
	if !l.HasCSSClass("mono-cells") {
		return nil
	}
	text := l.Text()
	var attrs *pango.AttrList
	for i, c := range cellSpacing(l, text, true) {
		_, size := utf8.DecodeRuneInString(text[i:])
		a := pango.NewAttrLetterSpacing(c.want - c.has)
		a.SetStartIndex(uint(i))
		a.SetEndIndex(uint(i + size))
		if attrs == nil {
			attrs = pango.NewAttrList()
		}
		attrs.Insert(a)
	}
	return attrs
}

// wide says whether a terminal shows a character in two cells: East Asian wide ones and emoji.
func wide(r rune) bool {
	for _, w := range [][2]rune{
		{0x1100, 0x115f}, {0x2e80, 0x303e}, {0x3041, 0x33ff}, {0x3400, 0x4dbf}, {0x4e00, 0x9fff},
		{0xa000, 0xa4cf}, {0xac00, 0xd7a3}, {0xf900, 0xfaff}, {0xfe30, 0xfe4f}, {0xff00, 0xff60},
		{0xffe0, 0xffe6}, {0x1f300, 0x1f64f}, {0x1f900, 0x1f9ff}, {0x20000, 0x3fffd},
	} {
		if w[0] <= r && r <= w[1] {
			return true
		}
	}
	return false
}
