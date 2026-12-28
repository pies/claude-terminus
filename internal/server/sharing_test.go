package server

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"claude-terminus/internal/shared"
)

var notAlnumTest = regexp.MustCompile(`[^A-Za-z0-9]`)

// Three computers: the desk is the main server of the attic and the laptop.
func TestSharing(t *testing.T) {
	attic, laptop, desk := stationAt(t), stationAt(t), stationAt(t)
	for _, s := range []*station{attic, laptop, desk} {
		home := t.TempDir()
		s.sharer.store = &shared.Store{Dir: filepath.Join(home, ".claude"), Home: home, Before: filepath.Join(home, "before")}
		s.sharer.file = filepath.Join(home, "sharing.json")
	}
	write := func(s *station, name, text string) {
		at := filepath.Join(s.sharer.store.Dir, name)
		os.MkdirAll(filepath.Dir(at), 0o755)
		if err := os.WriteFile(at, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(s *station, name string) string {
		data, _ := os.ReadFile(filepath.Join(s.sharer.store.Dir, name))
		return string(data)
	}
	write(desk, "CLAUDE.md", "Be brief")
	write(desk, "skills/tea/SKILL.md", "Tea")
	write(attic, "skills/jam/SKILL.md", "Jam")
	write(laptop, "CLAUDE.md", "Be polite")

	links := []string{attic.link(t), laptop.link(t)}
	k := desk.enter(t)
	for _, l := range links {
		for _, c := range ask(t, k, Call{Do: "add-computer", Text: l, Work: true}).Computers {
			ask(t, k, Call{Do: "computer-kind", Text: c.ID, Work: true, Trust: true})
		}
	}
	done, ended := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() { close(done); <-ended }) // it writes to the folders
	go func() { desk.serveLists(20*time.Millisecond, done); close(ended) }()
	all := func() []Sharing { return ask(t, k, Call{Do: "sharing"}).Sharing }
	eventually(t, "both are connected", func() bool { a := all(); return len(a) == 2 && a[0].There && a[1].There })
	first, second := all()[0].ID, all()[1].ID

	// Nothing goes over before the user wants it, and they see what would.
	r := ask(t, k, Call{Do: "share", Share: &ShareCall{ID: first, Do: "preview"}})
	if c := r.Preview.Changes; len(c) != 3 || c[0].Name != "CLAUDE.md" || c[0].ToHere || c[1].Name != "skills/jam" || !c[1].ToHere {
		t.Errorf("%+v", c)
	}
	time.Sleep(200 * time.Millisecond)
	if read(attic, "CLAUDE.md") != "" || read(desk, "skills/jam/SKILL.md") != "" {
		t.Error("shared without being asked")
	}

	ask(t, k, Call{Do: "share", Share: &ShareCall{ID: first, Do: "on"}})
	eventually(t, "the two are the same", func() bool {
		return read(attic, "CLAUDE.md") == "Be brief" && read(attic, "skills/tea/SKILL.md") == "Tea" && read(desk, "skills/jam/SKILL.md") == "Jam"
	})

	// The laptop has a CLAUDE.md of its own: the user chooses, and the attic gets that one too.
	ask(t, k, Call{Do: "share", Share: &ShareCall{ID: second, Do: "on"}})
	eventually(t, "the user has to choose", func() bool { return desk.Overview().Differ == 1 })
	eventually(t, "the rest is there", func() bool { return read(laptop, "skills/jam/SKILL.md") == "Jam" })
	if a := all(); len(a[1].Differ) != 1 || a[1].Differ[0].Name != "CLAUDE.md" {
		t.Errorf("%+v", a)
	}
	p := ask(t, k, Call{Do: "share", Share: &ShareCall{ID: second, Do: "show", Name: "CLAUDE.md"}}).Preview
	if string(p.Here.Files[0].Data) != "Be brief" || string(p.There.Files[0].Data) != "Be polite" {
		t.Errorf("%+v", p)
	}
	ask(t, k, Call{Do: "share", Share: &ShareCall{ID: second, Do: "there", Name: "CLAUDE.md"}})
	eventually(t, "all have the laptop's", func() bool { return read(desk, "CLAUDE.md") == "Be polite" && read(attic, "CLAUDE.md") == "Be polite" })
	if desk.Overview().Differ != 0 {
		t.Error("it is still to be chosen")
	}

	// A change on one gets to all, and so does a removal.
	write(attic, "skills/jam/SKILL.md", "Plum jam")
	eventually(t, "the change is on the laptop", func() bool { return read(laptop, "skills/jam/SKILL.md") == "Plum jam" })
	os.RemoveAll(filepath.Join(laptop.sharer.store.Dir, "skills/jam"))
	eventually(t, "it is removed", func() bool {
		return read(attic, "skills/jam/SKILL.md") == "" && read(desk, "skills/jam/SKILL.md") == ""
	})

	// Claude's memory of a repository that is in another folder there; both indexes are put together.
	for s, folder := range map[*station]string{desk: "work/shop", laptop: "code/shop"} {
		repo := filepath.Join(s.sharer.store.Home, folder)
		os.MkdirAll(filepath.Join(repo, ".git"), 0o755)
		os.WriteFile(filepath.Join(repo, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644)
		os.MkdirAll(filepath.Join(repo, ".git", "objects"), 0o755)
		os.MkdirAll(filepath.Join(repo, ".git", "refs"), 0o755)
		os.WriteFile(filepath.Join(repo, ".git", "config"), []byte("[remote \"origin\"]\n\turl = https://example.com/me/shop\n"), 0o644)
	}
	ask(t, k, Call{Do: "share", Share: &ShareCall{ID: second, Do: "off"}})
	time.Sleep(200 * time.Millisecond) // no pass is under way
	for s, folder := range map[*station]string{desk: "work/shop", laptop: "code/shop"} {
		s.sharer.store.Reset(func() []string { return []string{filepath.Join(s.sharer.store.Home, folder)} })
	}
	note := func(s *station, folder, name string) string {
		return "projects/" + notAlnumTest.ReplaceAllString(filepath.Join(s.sharer.store.Home, folder), "-") + "/memory/" + name
	}
	write(desk, note(desk, "work/shop", "tea.md"), "Tea")
	write(desk, note(desk, "work/shop", "MEMORY.md"), "- tea\n")
	write(laptop, note(laptop, "code/shop", "MEMORY.md"), "- jam\n")
	ask(t, k, Call{Do: "share", Share: &ShareCall{ID: second, Do: "on"}})
	eventually(t, "the note is in the laptop's folder", func() bool { return read(laptop, note(laptop, "code/shop", "tea.md")) == "Tea" })
	eventually(t, "the indexes are one", func() bool {
		return read(laptop, note(laptop, "code/shop", "MEMORY.md")) == "- tea\n- jam\n" && read(desk, note(desk, "work/shop", "MEMORY.md")) == "- tea\n- jam\n"
	})
	os.Remove(filepath.Join(laptop.sharer.store.Dir, note(laptop, "code/shop", "tea.md")))
	eventually(t, "the note is removed here too", func() bool { return read(desk, note(desk, "work/shop", "tea.md")) == "" })

	// Off, each goes its own way.
	ask(t, k, Call{Do: "share", Share: &ShareCall{ID: first, Do: "off"}})
	write(desk, "skills/tea/SKILL.md", "Green tea")
	eventually(t, "the laptop has it", func() bool { return read(laptop, "skills/tea/SKILL.md") == "Green tea" })
	time.Sleep(200 * time.Millisecond)
	if read(attic, "skills/tea/SKILL.md") != "Tea" {
		t.Error("it went to a computer that it is off for")
	}

	// Another client of the attic can't write there.
	app := attic.enter(t)
	if _, err := app.Call(Call{Do: "shared-put", Shared: &SharedCall{Name: "hooks/x", Content: &shared.Content{Files: []shared.File{{Data: []byte("x")}}}}}); err == nil || !strings.Contains(err.Error(), "main server") {
		t.Error(err)
	}
}
