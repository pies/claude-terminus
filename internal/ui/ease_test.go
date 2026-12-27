package ui

import (
	"fmt"
	"math"
	"os"
	"testing"
	"time"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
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
		adj := conv.scroll.VAdjustment()
		away, frames := 0.0, 0 // how far from the end it ever was painted: the position alone was right before
		gdk.BaseFrameClock(win.FrameClock()).ConnectAfterPaint(func() {
			if b, ok := conv.list.ComputeBounds(conv.scroll); ok {
				frames++
				if g := math.Abs(float64(b.Y()+b.Height()) - float64(conv.scroll.Height())); g > 1 {
					away = max(away, g)
					moves++
				}
			}
		})
		conv.load(h)
		for end := time.Now().Add(2500 * time.Millisecond); time.Now().Before(end); {
			if !glib.MainContextDefault().Iteration(false) {
				time.Sleep(time.Millisecond)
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
		if conv.from != c.from || hidden != max(0, c.from-1) || gap > 1 || away > 0 || frames == 0 || !conv.stick {
			t.Errorf("want from %d, at the end (follows: %v)", c.from, conv.stick)
		}
		win.Destroy()
	}
}

// When the line below the conversation gets taller, as with the button "Run in Background", the
// last row must stay above it. (TERMINUS_LEAKS: it needs a display, as TestLeaks.)
func TestTallerLineBelow(t *testing.T) {
	if os.Getenv("TERMINUS_LEAKS") == "" {
		t.Skip("set TERMINUS_LEAKS=1 to run it; it needs a display")
	}
	adw.Init()
	h := &claude.History{}
	for i := range 20 {
		h.Items = append(h.Items, claude.Item{Text: fmt.Sprintf("Message %d, with\n\n- a list\n- of two", i)})
	}
	conv := NewConversation("taller", t.TempDir(), "", "", false)
	win := gtk.NewWindow()
	win.SetDefaultSize(900, 700)
	win.SetChild(conv)
	win.Present()
	conv.toBack.SetVisible(false)
	conv.status.SetText("Working…")
	conv.status.SetVisible(true)
	conv.spinner.SetVisible(true)
	spin(200 * time.Millisecond)
	conv.load(h)
	spin(500 * time.Millisecond)
	for _, show := range []bool{true, false, true} {
		was := conv.scroll.Height()
		conv.toBack.SetVisible(show)
		spin(300 * time.Millisecond)
		b, ok := conv.list.ComputeBounds(conv.scroll)
		if !ok || was == conv.scroll.Height() {
			t.Fatalf("the line did not change its height (%d)", was)
		}
		if gap := float64(b.Y()+b.Height()) - float64(conv.scroll.Height()); math.Abs(gap) > 1 {
			t.Errorf("button %v: the last row is %.0f px below the view", show, gap)
		}
	}
	win.Destroy()
}
