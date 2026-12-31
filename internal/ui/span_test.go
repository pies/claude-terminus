package ui

import (
	"os"
	"testing"
	"time"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"terminus/internal/claude"
)

// A press selects from the character under the pointer, also the first of a code block, which has
// padding around its text. (TERMINUS_LEAKS: it needs a display, as TestLeaks.)
func TestSpotInCode(t *testing.T) {
	if os.Getenv("TERMINUS_LEAKS") == "" {
		t.Skip("set TERMINUS_LEAKS=1 to run it; it needs a display")
	}
	adw.Init()
	NewStyle().Apply()
	conv := NewConversation("code", t.TempDir(), "", "", false)
	win := gtk.NewWindow()
	win.SetDefaultSize(900, 700)
	win.SetChild(conv)
	win.Present()
	fill(conv, &claude.History{Items: []claude.Item{{Text: "Some words first.\n\n```\nabcdef\nghijkl\n```\n\nAnd after."}}})
	spin(500 * time.Millisecond)
	labels := rowLabels(conv.list.RowAtIndex(conv.answers[0].Index()))
	if len(labels) != 3 {
		t.Fatalf("%d labels", len(labels))
	}
	for i, pad := range []struct{ x, y float64 }{{0, 0}, {10, 8}, {0, 0}} { // as in style.css
		l := labels[i]
		b, _ := l.ComputeBounds(conv.list)
		_, size := l.Layout().Size()
		lines := l.Layout().LineCount()
		high := float64(size) / float64(lines) / pango.SCALE
		x, y := float64(b.X())+pad.x, float64(b.Y())+pad.y
		wide := float64(l.Layout().IndexToPos(1).X()) / pango.SCALE
		for _, c := range []struct {
			x, y float64
			at   int
		}{{-3, high / 2, 0}, {1, 1, 0}, {wide * 0.4, high / 2, 0}, {wide * 0.7, high / 2, 1}, {wide * 0.4, high - 1, 0}, {wide * 0.4, high + 2, 7}} {
			if c.at == 7 && lines == 1 {
				continue
			}
			if s := spotAt(conv.list, x+c.x, y+c.y); s.at != c.at || s.l == nil || s.l.Text() != l.Text() {
				t.Errorf("label %d at %.1f, %.1f: character %d, not %d", i, c.x, c.y, s.at, c.at)
			}
		}
	}
	win.Close()
	spin(50 * time.Millisecond)
}
