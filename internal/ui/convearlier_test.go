package ui

import "testing"

func TestHideFrom(t *testing.T) {
	for _, c := range []struct{ n, from, want int }{
		{10, 1, 1}, {201, 1, 1}, {202, 1, 52}, {1740, 1, 1590}, {1741, 1590, 1590}, {1791, 1590, 1641},
	} {
		if got := hideFrom(c.n, c.from); got != c.want {
			t.Errorf("hideFrom(%d, %d) = %d, want %d", c.n, c.from, got, c.want)
		}
	}
}

func TestPinnedHidden(t *testing.T) { // the prompt is among the hidden rows: it is still pinned
	if i := pinnedPrompt([]promptSpan{{0, 0, 0}, {0, 0, 0}, {900, 950, 890}}, 300); i != 1 {
		t.Error(i)
	}
}
