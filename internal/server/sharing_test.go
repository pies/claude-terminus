package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"claude-terminus/internal/shared"
)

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
		ask(t, k, Call{Do: "add-computer", Text: l})
	}
	done := make(chan struct{})
	t.Cleanup(func() { close(done) })
	go desk.serveLists(20*time.Millisecond, done)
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
