package shared

import (
	"fmt"
	"testing"
)

func TestDiff(t *testing.T) {
	file := func(text string) *Content { return &Content{Files: []File{{Data: []byte(text)}}} }
	d := Diff("CLAUDE.md", file("1\n2\n3\n4\n5\n6\n7\n8\n9\nx\n"), file("1\n2\n3\n4\nfive\n6\n7\n8\n9\nx\ny\n"))
	if got := fmt.Sprint(d); got != "[{CLAUDE.md [{2 9 2 10 [ 2  3  4 -5 +five  6  7  8  9  x +y]}] false}]" {
		t.Error(got)
	}
	d = Diff("settings/theme", &Content{Setting: []byte(`"dark"`)}, &Content{})
	if got := fmt.Sprint(d); got != `[{settings/theme [{1 1 1 0 [-"dark"]}] false}]` {
		t.Error(got)
	}
	d = Diff("skills/x", &Content{Dir: true, Files: []File{{Path: "a", Data: []byte("1")}, {Path: "b", Data: []byte("1")}}}, &Content{Dir: true, Files: []File{{Path: "a", Data: []byte("1")}, {Path: "b", Data: []byte{0xff}}}})
	if len(d) != 1 || d[0].Path != "skills/x/b" {
		t.Errorf("%+v", d)
	}
}
