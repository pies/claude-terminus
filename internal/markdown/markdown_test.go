package markdown

import (
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInline(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "todo.go"), nil, 0o644)
	for _, c := range []struct{ in, want string }{
		{"a **b** c", "a <b>b</b> c"},
		{"a *b* c * d", "a <i>b</i> c * d"},
		{"*a* *b*", "<i>a</i> <i>b</i>"},
		{"__b__ and __c__.", "<b>b</b> and <b>c</b>."},
		{"2 * 3 * 4", "2 * 3 * 4"},
		{"__init__.py", "__init__.py"},
		{"a < b & c", "a &lt; b &amp; c"},
		{"see https://x.io/a_b_c.", `see <a href="https://x.io/a_b_c">https://x.io/a_b_c</a>.`},
		{"**https://x.io**", `<b><a href="https://x.io">https://x.io</a></b>`},
		{"[name](https://x.io/?a=1&b=2)", `<a href="https://x.io/?a=1&amp;b=2">name</a>`},
		{"odd ` tick", "odd ` tick"},
		{"~~old~~", "<s>old</s>"},
	} {
		if got := Inline(c.in, dir); got != c.want {
			t.Errorf("Inline(%q)\n got %s\nwant %s", c.in, got, c.want)
		}
	}
	got := Inline("in todo.go:12, and `todo.go`", dir)
	if strings.Count(got, "<a href=") != 2 || !strings.Contains(got, "todo.go#L12") {
		t.Errorf("paths: %s", got)
	}
	if got := Inline("**bold `code` more**", dir); !strings.HasPrefix(got, "<b>bold <span") || !strings.HasSuffix(got, "more</b>") {
		t.Errorf("code in bold: %s", got)
	}
}

func TestRender(t *testing.T) {
	text := "# Title\npara one\n\n- a\n- [x] b\n\n```go\nx := 1 < 2\n\ny()\n```\n| A | B |\n|---|---|\n| 1 | `2` |\nafter"
	blocks := Render(text, "")
	var kinds []Kind
	for _, b := range blocks {
		kinds = append(kinds, b.Kind)
	}
	if len(kinds) != 5 || kinds[2] != Code || kinds[3] != Table || kinds[4] != Text {
		t.Fatalf("kinds %v", kinds)
	}
	if blocks[2].Plain != "x := 1 < 2\n\ny()" {
		t.Errorf("code %q", blocks[2].Plain)
	}
	if !blocks[3].Head || len(blocks[3].Rows) != 2 || blocks[3].Rows[0][0] != "<b>A</b>" {
		t.Errorf("table %+v", blocks[3])
	}
	// While it streams in, what is complete stays the same, and the markup is always well formed.
	for i := range text {
		for _, b := range Render(text[:i], "") {
			for _, m := range append([]string{b.Markup}, flat(b.Rows)...) {
				d := xml.NewDecoder(strings.NewReader("<m>" + m + "</m>"))
				for {
					if _, err := d.Token(); err == io.EOF {
						break
					} else if err != nil {
						t.Fatalf("%q: %v in %s", text[:i], err, m)
					}
				}
			}
		}
	}
}

func flat(rows [][]string) (out []string) {
	for _, r := range rows {
		out = append(out, r...)
	}
	return
}

func TestFinished(t *testing.T) {
	for in, want := range map[string]string{
		"":                                "",
		"One and":                         "",
		"One and\ntwo.\n":                 "",
		"One.\n\nTwo":                     "One.",
		"One.\r\n\r\nTwo":                 "One.",
		"One.\n\nTwo.\n\n":                "One.\n\nTwo.",
		"List:\n- a\n- b":                 "List:\n- a",
		"List:\n- a\n  more":              "List:",
		"1. a\n2":                         "",
		"1. a\n2. ":                       "1. a",
		"Do:\n```sh\nls\n\n- x\n":         "Do:",
		"Do:\n```sh\nls\n\n```\nso":       "Do:\n```sh\nls\n\n```",
		"Do:\n```sh\nls\n``":              "Do:",
		"See:\n| a | b |\n|---|---|\n| 1": "See:",
		"| a |\n|---|\n| 1 |\nSo it\n":    "| a |\n|---|\n| 1 |",
		"# Head\nText":                    "",
		"# Head\n\nText":                  "# Head",
	} {
		if got := Finished(in); got != want {
			t.Errorf("%q: %q, not %q", in, got, want)
		}
	}
}
