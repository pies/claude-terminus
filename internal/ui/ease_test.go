package ui

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"claude-terminus/internal/claude"
)

// A conversation that was just read comes in by parts: all of it must be there after, with
// the view at its end. (TERMINUS_LEAKS: it needs a display, as TestLeaks.)
func TestEase(t *testing.T) {
	if os.Getenv("TERMINUS_LEAKS") == "" {
		t.Skip("set TERMINUS_LEAKS=1 to run it; it needs a display")
	}
	adw.Init()
	for _, c := range []struct{ rows, from int }{{10, 0}, {90, 1}, {170, 1}, {340, 155}} {
		h := &claude.History{}
		for i := range c.rows {
			h.Items = append(h.Items, claude.Item{Text: fmt.Sprintf("Message %d, with\n\n- a list\n- of two", i)})
		}
		conv := NewConversation("ease", t.TempDir(), "", "", false)
		win := gtk.NewWindow()
		win.SetDefaultSize(900, 700)
		win.SetChild(conv)
		win.Present()
		spin(200 * time.Millisecond)
		conv.load(h)
		spin(2500 * time.Millisecond)
		adj := conv.scroll.VAdjustment()
		gap := adj.Upper() - adj.PageSize() - adj.Value()
		hidden := 0
		for i := 1; i < conv.rowCount(); i++ {
			if r := conv.list.RowAtIndex(i); !r.Visible() {
				hidden++
			}
		}
		t.Logf("%d rows: from %d, %d hidden, %.0f px from the end", c.rows, conv.from, hidden, gap)
		if conv.from != c.from || hidden != max(0, c.from-1) || gap > 1 || !conv.stick {
			t.Errorf("want from %d, at the end (follows: %v)", c.from, conv.stick)
		}
		win.Destroy()
	}
}
