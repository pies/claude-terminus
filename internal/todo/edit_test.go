package todo

import (
	"strings"
	"testing"
)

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

func TestAddUnder(t *testing.T) {
	list := "- Shop ^tth1\n  - Release ^aaa1\n    - Tag it ^sss1\n  - Other ^aaa2\n\n- Home ^tth2\n"
	got, ok := addUnder(list, "aaa1", "Write the email ^sss2")
	want := "- Shop ^tth1\n  - Release ^aaa1\n    - Tag it ^sss1\n    - Write the email ^sss2\n  - Other ^aaa2\n\n- Home ^tth2\n"
	if !ok || got != want {
		t.Fatalf("got %q", got)
	}
	got, ok = addUnder(list, "aaa2", "Last one")
	if !ok || !strings.Contains(got, "  - Other ^aaa2\n    - Last one\n\n- Home") {
		t.Fatalf("at the end of a theme: %q", got)
	}
	if _, ok := addUnder(list, "zz", "x"); ok {
		t.Fatal("no such item")
	}
	if e := (Entry{Text: "Tag it", Under: "Release"}); e.line() != `Tag it (a subtask of "Release")` {
		t.Fatal(e.line())
	}
}

func TestCrowded(t *testing.T) {
	list := "- Shop\n" + strings.Repeat("  - a task\n", 7) + "  + done one\n\n- Home\n" + strings.Repeat("  - b task\n", 6)
	got := crowded(Parse(list))
	if len(got) != 1 || got[0] != "- Shop (7 open items under it)" {
		t.Fatalf("%q", got)
	}
}
