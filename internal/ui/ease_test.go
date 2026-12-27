package ui

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/glib/v2"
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
	moves := 0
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
		adj := conv.scroll.VAdjustment()
		away := 0.0 // how far from the end it ever was, after any frame
		for end := time.Now().Add(2500 * time.Millisecond); time.Now().Before(end); {
			if !glib.MainContextDefault().Iteration(false) {
				time.Sleep(time.Millisecond)
			}
			if g := adj.Upper() - adj.PageSize() - adj.Value(); g > 1 {
				away = max(away, g)
				moves++
			}
		}
		gap := adj.Upper() - adj.PageSize() - adj.Value()
		hidden := 0
		for i := 1; i < conv.rowCount(); i++ {
			if r := conv.list.RowAtIndex(i); !r.Visible() {
				hidden++
			}
		}
		t.Logf("%d rows: from %d, %d hidden, %.0f px from the end; at most %.0f before (%d times)", c.rows, conv.from, hidden, gap, away, moves)
		if conv.from != c.from || hidden != max(0, c.from-1) || gap > 1 || away > 0 || !conv.stick {
			t.Errorf("want from %d, at the end (follows: %v)", c.from, conv.stick)
		}
		win.Destroy()
	}
}
