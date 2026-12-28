package shared

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func (s *Store) memoryOf(path string) string {
	return "projects/" + slug(filepath.Join(s.Home, path)) + "/memory/"
}

func TestMemory(t *testing.T) {
	a, b := store(t, nil), store(t, nil)
	a.write(t, a.memoryOf("work/shop")+"tea.md", "Tea")
	a.write(t, a.memoryOf("work/shop")+"MEMORY.md", "- [Tea](tea.md)\n")
	a.write(t, "projects/-tmp-x/memory/no.md", "no")
	b.write(t, b.memoryOf("work/shop")+"MEMORY.md", "- [Jam](jam.md)\n")
	base := map[string]string{}
	d := both(t, a, b, base)
	if len(d) != 1 || d[0].Name != "memory/~-work-shop/MEMORY.md" {
		t.Fatalf("%+v", d)
	}
	if b.read(b.memoryOf("work/shop")+"tea.md") != "Tea" || b.read("projects/-tmp-x/memory/no.md") != "-" {
		t.Error("the notes are not there, or too many")
	}
	x, _ := a.Get(d[0].Name)
	y, _ := b.Get(d[0].Name)
	if c, ok := Merge(d[0].Name, x, y); !ok || string(c.Files[0].Data) != "- [Tea](tea.md)\n- [Jam](jam.md)\n" {
		t.Errorf("%v %+v", ok, c)
	}
	if _, ok := Merge("memory/~-work-shop/tea.md", x, y); ok {
		t.Error("a note was merged")
	}
	for _, bad := range []string{"memory/../x", "memory/~-x/.hidden", "memory/a/b/c", "memory/x.y/z"} {
		if check(bad) == nil {
			t.Error(bad)
		}
	}
}

func TestMatch(t *testing.T) {
	s := store(t, nil)
	repo := filepath.Join(s.Home, "work/shop")
	os.MkdirAll(repo, 0o755)
	for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", "git@example.com:me/shop.git"}} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	s.Folders = func() []string { return []string{repo, s.Home} }
	here := s.Projects()
	if !maps.Equal(here, map[string]string{"~-work-shop": "example.com/me/shop"}) {
		t.Errorf("%v", here)
	}
	for url, want := range map[string]string{"https://key@Example.com/me/shop": "example.com/me/shop", "ssh://git@example.com:22/me/shop.git": "example.com:22/me/shop", "/srv/shop.git": "", "../shop": ""} {
		if got := repoFrom(url); got != want {
			t.Errorf("%s: %q", url, got)
		}
	}
	m := Match(here, map[string]string{"~-code-shop": "example.com/me/shop", "~-x": "example.com/me/x"})
	if !maps.Equal(m, map[string]string{"~-work-shop": "~-code-shop"}) {
		t.Errorf("%v", m)
	}
	if m := Match(here, map[string]string{"~-a": "example.com/me/shop", "~-b": "example.com/me/shop"}); len(m) != 0 {
		t.Errorf("one of two: %v", m)
	}
	if m := Match(here, map[string]string{"~-work-shop": "example.com/me/shop"}); len(m) != 0 {
		t.Errorf("the same: %v", m)
	}
	if got := Translate("memory/~-work-shop/tea.md", m); got != "memory/~-code-shop/tea.md" {
		t.Error(got)
	}
	got := Named(map[string]string{"memory/~-code-shop/tea.md": "1", "memory/~-work-shop/old.md": "2", "CLAUDE.md": "3"}, m)
	if !maps.Equal(got, map[string]string{"memory/~-work-shop/tea.md": "1", "CLAUDE.md": "3"}) {
		t.Errorf("%v", got)
	}
}
