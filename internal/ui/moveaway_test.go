package ui

import (
	"strings"
	"testing"

	"claude-terminus/internal/server"
)

func TestMoveText(t *testing.T) {
	const always = "The conversation moves"
	shop := server.Folder{There: true, Repo: "example.com/shop", Branch: "main"}
	with := func(change func(*server.Folder)) *server.Folder { f := shop; change(&f); return &f }
	for _, c := range []struct {
		from, there *server.Folder
		want        []string
	}{
		{&shop, &server.Folder{}, []string{"There is no such folder on Attic."}},
		{&shop, &shop, []string{always}},
		{nil, &shop, []string{always}},
		{with(func(f *server.Folder) { f.Changed, f.Unpushed = 1, 2 }), &shop, []string{"Stays on this computer: 1 changed file not committed, 2 commits not pushed.", always}},
		{&shop, with(func(f *server.Folder) { f.Repo, f.Changed = "", 3 }), []string{"The folder there is not from the same repository.", "The folder there has 3 changed files", always}},
		{&shop, with(func(f *server.Folder) { f.Branch = "" }), []string{"The branch is “main” on this computer, and none on Attic.", always}},
	} {
		got := strings.Split(moveText(c.from, c.there, "this computer", "Attic"), "\n")
		if len(got) != len(c.want) {
			t.Errorf("%q", got)
			continue
		}
		for i := range got {
			if !strings.HasPrefix(got[i], c.want[i]) {
				t.Errorf("%q, not %q", got[i], c.want[i])
			}
		}
	}
}
