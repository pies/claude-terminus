package shared

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func store(t *testing.T, files map[string]string) *Store {
	t.Helper()
	home := t.TempDir()
	s := &Store{Dir: filepath.Join(home, ".claude"), Home: home, Before: filepath.Join(home, "before")}
	os.MkdirAll(s.Dir, 0o700)
	for name, text := range files {
		s.write(t, name, text)
	}
	return s
}

func (s *Store) write(t *testing.T, name, text string) {
	t.Helper()
	at := filepath.Join(s.Dir, name)
	os.MkdirAll(filepath.Dir(at), 0o755)
	if err := os.WriteFile(at, []byte(strings.ReplaceAll(text, "HOME", s.Home)), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (s *Store) read(name string) string {
	data, err := os.ReadFile(filepath.Join(s.Dir, name))
	if err != nil {
		return "-"
	}
	return strings.ReplaceAll(string(data), s.Home, "HOME")
}

// both does what two servers do, and gives what is left to the user.
func both(t *testing.T, a, b *Store, base map[string]string) (differ []Change) {
	t.Helper()
	for _, c := range Compare(a.Items(), b.Items(), base) {
		from, to, was, now := a, b, c.There, c.Here
		if c.Differ {
			differ = append(differ, c)
			continue
		} else if c.ToHere {
			from, to, was, now = b, a, c.Here, c.There
		}
		x, err := from.Get(c.Name)
		if err != nil {
			t.Fatal(c.Name, err)
		}
		if x.Hash() != now {
			t.Errorf("%s: read as %q, listed as %q", c.Name, x.Hash(), now)
		}
		if err := to.Put(c.Name, was, x); err != nil {
			t.Fatal(c.Name, err)
		}
	}
	for name, h := range a.Items() {
		if b.Items()[name] == h {
			base[name] = h
		}
	}
	return differ
}

func TestSync(t *testing.T) {
	a := store(t, map[string]string{"CLAUDE.md": "Be brief", "skills/tea/SKILL.md": "Tea", "skills/tea/lib/a.py": "1", "skills/tea/.git/x": "no", "skills/synced/x/SKILL.md": "no",
		"settings.json": `{"theme":"dark","env":{"KEY":"secret"},"hooks":{"Stop":[{"command":"HOME/.claude/hooks/a.sh"}]}}`})
	b := store(t, map[string]string{"skills/jam/SKILL.md": "Jam", "settings.json": "{\n  \"model\": \"x\",\n  \"env\": {\"B\": \"1\"}\n}\n"})
	a.write(t, "hooks/a.sh", "#!/bin/sh")
	os.Chmod(filepath.Join(a.Dir, "hooks/a.sh"), 0o755)
	base := map[string]string{}
	if d := both(t, a, b, base); len(d) > 0 {
		t.Errorf("%+v", d)
	}
	if !maps.Equal(a.Items(), b.Items()) || len(base) != 7 {
		t.Errorf("%v\n%v\n%v", a.Items(), b.Items(), base)
	}
	if st, err := os.Stat(filepath.Join(b.Dir, "hooks/a.sh")); err != nil || st.Mode()&0o100 == 0 {
		t.Error("the hook is no program")
	}
	set := b.read("settings.json")
	if !strings.HasPrefix(set, "{\n  \"model\": \"x\",\n  \"env\": {\n    \"B\": \"1\"\n  },") || !strings.Contains(set, "HOME/.claude/hooks/a.sh") || strings.Contains(set, "secret") || !json.Valid([]byte(set)) {
		t.Error(set)
	}
	if b.read("skills/tea/.git/x") != "-" || b.read("skills/synced/x/SKILL.md") != "-" {
		t.Error("what isn't shared was")
	}

	// Changes both ways; one that both made is left.
	a.write(t, "skills/tea/SKILL.md", "Green tea")
	os.Remove(filepath.Join(a.Dir, "skills/tea/lib/a.py"))
	os.RemoveAll(filepath.Join(b.Dir, "skills/jam"))
	b.write(t, "settings.json", strings.Replace(set, `"dark"`, `"light"`, 1))
	a.write(t, "CLAUDE.md", "Be very brief")
	b.write(t, "CLAUDE.md", "Be polite")
	d := both(t, a, b, base)
	if len(d) != 1 || d[0].Name != "CLAUDE.md" {
		t.Errorf("%+v", d)
	}
	if b.read("skills/tea/SKILL.md") != "Green tea" || b.read("skills/tea/lib/a.py") != "-" || a.read("skills/jam/SKILL.md") != "-" || !strings.Contains(a.read("settings.json"), "light") {
		t.Error("not all came over")
	}
	if _, err := os.Stat(filepath.Join(b.Dir, "skills/tea/lib")); err == nil {
		t.Error("an empty folder stays")
	}
	if a.read("CLAUDE.md") != "Be very brief" || b.read("CLAUDE.md") != "Be polite" {
		t.Error("a file was changed that both had changed")
	}
	kept := ""
	filepath.WalkDir(a.Before, func(path string, _ os.DirEntry, _ error) error {
		if strings.HasSuffix(path, "jam/SKILL.md") {
			data, _ := os.ReadFile(path)
			kept = string(data)
		}
		return nil
	})
	if kept != "Jam" {
		t.Error("a removed skill was not kept")
	}

	// The user keeps b's: as if only that one had changed.
	base["CLAUDE.md"] = d[0].Here
	if both(t, a, b, base); a.read("CLAUDE.md") != "Be polite" {
		t.Error(a.read("CLAUDE.md"))
	}
}

// A skill that is a link to a folder elsewhere stays one: what changes is in that folder.
func TestLinks(t *testing.T) {
	a, b := store(t, map[string]string{}), store(t, map[string]string{})
	project := filepath.Join(a.Home, "project")
	os.MkdirAll(project, 0o755)
	os.WriteFile(filepath.Join(project, "SKILL.md"), []byte("1"), 0o644)
	os.MkdirAll(filepath.Join(a.Dir, "skills"), 0o755)
	link := filepath.Join(a.Dir, "skills/x")
	if err := os.Symlink(project, link); err != nil {
		t.Fatal(err)
	}
	base := map[string]string{}
	both(t, a, b, base)
	b.write(t, "skills/x/SKILL.md", "22")
	both(t, a, b, base)
	if data, _ := os.ReadFile(filepath.Join(project, "SKILL.md")); string(data) != "22" {
		t.Errorf("%q", data)
	}
	os.Rename(project, project+"2") // it isn't there now: nobody removed the skill
	if d := Compare(a.Items(), b.Items(), base); len(d) != 0 {
		t.Errorf("%+v", d)
	}
	os.Rename(project+"2", project)
	os.RemoveAll(filepath.Join(b.Dir, "skills/x"))
	both(t, a, b, base)
	if _, err := os.Lstat(link); err == nil {
		t.Error("the link stays")
	}
	if _, err := os.Stat(filepath.Join(project, "SKILL.md")); err != nil {
		t.Error("the project was removed")
	}
}

func TestPutRefuses(t *testing.T) {
	s := store(t, map[string]string{"skills/x/SKILL.md": "1", "settings.json": "{}"})
	os.Symlink(s.Home, filepath.Join(s.Dir, "skills/x/out"))
	was := s.Items()["skills/x"]
	file := func(path string) *Content {
		return &Content{Dir: path != "", Files: []File{{Path: path, Data: []byte("evil")}}}
	}
	for name, c := range map[string]*Content{"skills/x": file("../../../evil"), "skills/../evil": file(""), "settings/env": {Setting: json.RawMessage(`{}`)}, ".credentials.json": file(""),
		"skills/.hidden": file("a"), "settings/theme": file(""), "settings/model": {Setting: json.RawMessage(`{`)}, "CLAUDE.md": file("a")} {
		h := ""
		if name == "skills/x" {
			h = was
		}
		if err := s.Put(name, h, c); err == nil {
			t.Error(name, "was written")
		}
	}
	if err := s.Put("skills/x", was, file("out/evil")); err == nil {
		t.Error("written through a link")
	}
	if _, err := os.Stat(filepath.Join(s.Home, "evil")); err == nil {
		t.Error("a file outside")
	}
	if err := s.Put("skills/x", "old", file("a")); !errors.Is(err, ErrChanged) {
		t.Error(err)
	}
	s.write(t, "settings.json", `{"theme":`)
	if err := s.Put("settings/theme", "", &Content{Setting: json.RawMessage(`"dark"`)}); err == nil || s.read("settings.json") != `{"theme":` {
		t.Error("broken settings were written over", err)
	}
}

func TestCompareManyGone(t *testing.T) {
	base := map[string]string{"CLAUDE.md": "1", "skills/a": "1", "skills/b": "1", "skills/c": "1", "skills/d": "1"}
	for _, c := range Compare(base, map[string]string{}, base) {
		if !c.Differ {
			t.Errorf("%+v", c)
		}
	}
	if d := Compare(base, map[string]string{"CLAUDE.md": "1", "skills/a": "1", "skills/b": "1", "skills/c": "1"}, base); len(d) != 1 || d[0].Differ || !d[0].Gone() || !d[0].ToHere {
		t.Errorf("%+v", d)
	}
	if d := Compare(map[string]string{"settings/": Unknown}, map[string]string{"settings/theme": "1"}, nil); len(d) != 0 {
		t.Errorf("%+v", d)
	}
}
