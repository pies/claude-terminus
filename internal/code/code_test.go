package code

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestHighlight(t *testing.T) {
	text := "package x // żółw\n\nfunc f() string { return \"é\" }\n"
	parts := map[string]string{}
	r := []rune(text)
	for _, s := range Highlight("/a/b.go", text) {
		parts[string(r[s.From:s.To])] = s.Colour
	}
	for part, want := range map[string]string{"// żółw": "comment", "f": "name", `"é"`: "string", "return": "keyword"} {
		found := false
		for p, c := range parts {
			found = found || c == want && (p == part || p == part+"\n")
		}
		if !found {
			t.Errorf("%s is no %s in %q", part, want, parts)
		}
	}
	if Highlight("x.unknown", "text") != nil || len(Highlight("run", "#!/bin/sh\necho hi # x\n")) == 0 {
		t.Error("the kind of file")
	}
}

func TestFind(t *testing.T) {
	for _, c := range []struct {
		text, search string
		want         [][2]int
	}{
		{"żab Żab żab", "żab", [][2]int{{0, 3}, {4, 7}, {8, 11}}},
		{"żab Żab", "Żab", [][2]int{{4, 7}}},
		{"aaaa", "aa", [][2]int{{0, 2}, {2, 4}}},
		{"a", "", nil}, {"a", "b", nil},
	} {
		if got := Find(c.text, c.search, 10); !slices.Equal(got, c.want) {
			t.Errorf("%q in %q: %v", c.search, c.text, got)
		}
	}
	if n := len(Find("aaaa", "a", 2)); n != 2 {
		t.Error("limit", n)
	}
}

func TestRead(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		p := filepath.Join(dir, name)
		os.WriteFile(p, []byte(text), 0o600)
		return p
	}
	if s, ok := Read(write("a", "\ufeffx\r\ny\rz")); !ok || s != "x\ny\nz" {
		t.Errorf("%q", s)
	}
	for _, p := range []string{write("b", "a\x00b"), write("c", "\xff\xfe"), write("d.html", "<p>"), dir, filepath.Join(dir, "none")} {
		if Shown(p) {
			t.Error(p)
		}
	}
}
