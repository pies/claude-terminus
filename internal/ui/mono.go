package ui

import (
	"unicode"

	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"
)

// Text lined up with spaces, as Claude's tables in code blocks, needs every character one cell
// wide. A character the monospace font lacks ("→" in Ubuntu Sans Mono) comes from another font,
// at another width, and moves the rest of its line. monoCells spaces such characters to one
// cell, or two for wide ones (CJK, emoji), as a terminal shows them.

// monoLabels are the labels kept to cells while they show, by label.
var monoLabels = map[uintptr]*gtk.Label{}

// monoCells keeps a monospace label's characters to cells.
func monoCells(l *gtk.Label) {
	id := glib.InternObject(l).Native()
	l.ConnectMap(func() { monoLabels[id] = l; l.SetAttributes(baseAttrs(l)) })
	l.ConnectUnmap(func() { delete(monoLabels, id) })
	l.AddCSSClass("mono-cells")
}

// realignMono measures again, as the font or its size changed.
func realignMono() {
	idle(func() {
		for _, l := range monoLabels {
			l.SetAttributes(baseAttrs(l))
		}
	})
}

// baseAttrs are a label's own attributes: for a monospace one, the spacing that keeps its
// characters to cells; nil if it needs none.
func baseAttrs(l *gtk.Label) *pango.AttrList {
	if !l.HasCSSClass("mono-cells") {
		return nil
	}
	text := l.Text()
	var attrs *pango.AttrList
	cell := 0
	widths := map[rune]int{}
	for i, r := range text {
		if r < 0x80 || unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) || r == 0x200d || r == 0xfe0f {
			continue
		}
		if cell == 0 {
			cell, _ = l.CreatePangoLayout("0").Size()
		}
		w, ok := widths[r]
		if !ok {
			w, _ = l.CreatePangoLayout(string(r)).Size()
			widths[r] = w
		}
		want := cell
		if wide(r) {
			want = 2 * cell
		}
		if w == want {
			continue
		}
		a := pango.NewAttrLetterSpacing(want - w)
		a.SetStartIndex(uint(i))
		a.SetEndIndex(uint(i + len(string(r))))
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
