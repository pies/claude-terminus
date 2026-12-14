package todo

import "testing"

func TestMoveTo(t *testing.T) {
	in := "- Shop ^aaaa\n  - Totals ^bbbb\n    - Cents ^cccc\n  - Search ^dddd\n\n- Home ^eeee\n  - Plants ^ffff\n"
	got, ok := moveTo(in, "bbbb", "home")
	want := "- Shop ^aaaa\n  - Search ^dddd\n\n- Home ^eeee\n  - Plants ^ffff\n  - Totals ^bbbb\n    - Cents ^cccc\n"
	if !ok || got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	got, ok = moveTo(in, "dddd", "")
	want = "- Search ^dddd\n\n- Shop ^aaaa\n  - Totals ^bbbb\n    - Cents ^cccc\n\n- Home ^eeee\n  - Plants ^ffff\n"
	if !ok || got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if _, ok := moveTo(in, "bbbb", "Garden"); ok {
		t.Error("moved to a theme that isn't there")
	}
}
