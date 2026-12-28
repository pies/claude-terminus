package server

import (
	"net"
	"sync"
	"testing"

	"claude-terminus/internal/project"
)

// workplace is a client's copy of the projects.
type workplace struct {
	*Client
	mu  sync.Mutex
	all map[string]project.Space
	w   Workspace
}

func (p *workplace) news(u *Update, _ *Overview) {
	if u == nil || u.Spaces == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.w = *u.Spaces
	for _, s := range u.Spaces.Spaces {
		p.all[s.ID] = s
	}
}

func (p *workplace) space(id string) project.Space {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.all[id]
}

func TestSpaces(t *testing.T) {
	_, path, s := onNetwork(t)
	app, phone := &workplace{all: map[string]project.Space{}}, &workplace{all: map[string]project.Space{}}
	c, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	if app.Client, err = Connect(c, app.news, func() {}); err != nil || !app.Projects {
		t.Fatal(err, app.Projects)
	}
	t.Cleanup(app.Close)
	ask(t, app.Client, Call{Do: "network", Text: "on"})
	r, err := Pair(newLink(t, app.Client), "phone")
	if err != nil {
		t.Fatal(err)
	}
	if phone.Client, err = r.Connect(phone.news, func() {}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(phone.Close)
	ask(t, app.Client, Call{Do: "spaces"})
	ask(t, phone.Client, Call{Do: "spaces"})

	const id = "11111111-2222-4222-8222-222222222222"
	yes := true
	shop := project.Space{ID: "w1", Project: &project.Project{Name: "Shop", Folder: "/", Vault: &yes, VaultCommand: "mine"},
		Tabs: []project.Tab{{Key: "a", ID: id, Cwd: "/"}, {Key: "f", File: "/plan.md", Cwd: "/"}}}
	put := ask(t, app.Client, Call{Do: "space-put", Space: &shop}).Spaces
	if len(put.Spaces) != 1 || put.Spaces[0].Seq == 0 {
		t.Fatalf("%+v", put)
	}
	ask(t, app.Client, Call{Do: "space-defaults", Defaults: &project.Defaults{Mode: "auto"}})
	eventually(t, "the phone has it", func() bool { return len(phone.space("w1").Tabs) == 2 })
	eventually(t, "and the defaults", func() bool {
		phone.mu.Lock()
		defer phone.mu.Unlock()
		return phone.w.Defaults.Mode == "auto" && phone.w.Kept && len(phone.w.IDs) == 1
	})

	// The phone writes a draft. It can't have this computer run something, or read files.
	there := phone.space("w1")
	there.Tabs = append([]project.Tab{}, there.Tabs...)
	there.Tabs[0].Draft = "Hello"
	there.Tabs[1].File = "/etc/passwd"
	pr := *there.Project
	pr.VaultCommand, pr.Icon = "evil", "🛒"
	there.Project = &pr
	ask(t, phone.Client, Call{Do: "space-put", Space: &there})
	eventually(t, "the app has it", func() bool { return app.space("w1").Tabs[0].Draft == "Hello" })
	if got := app.space("w1"); got.Project.VaultCommand != "mine" || got.Project.Icon != "🛒" || got.Tabs[1].File != "/plan.md" {
		t.Errorf("%+v %+v", got.Project, got.Tabs)
	}
	for what, call := range map[string]Call{
		"forget one":        {Do: "space-drop", Text: "w1"},
		"a window":          {Do: "space-put", Space: &project.Space{ID: "w2"}},
		"the name is taken": {Do: "space-put", Space: &project.Space{ID: "w2", Project: &project.Project{Name: "Shop"}}},
	} {
		if _, err := phone.Call(call); err == nil {
			t.Error("a phone could:", what)
		}
	}
	ask(t, phone.Client, Call{Do: "space-put", Space: &project.Space{ID: "w3", Project: &project.Project{Name: "Garden"}}})
	eventually(t, "a project made there comes closed", func() bool { return app.space("w3").Closed > 0 })

	// What is based on an older state is not taken.
	shop.Seq = put.Spaces[0].Seq
	if _, err := app.Call(Call{Do: "space-put", Space: &shop}); !IsChanged(err) {
		t.Error(err)
	}

	// After /clear the tab has the new conversation.
	const next = "21111111-2222-4222-8222-222222222222"
	s.spaces.renamed(id, next)
	eventually(t, "the tab goes on", func() bool { return phone.space("w1").Tabs[0].ID == next })

	// All is there after a restart.
	again := newSpaces()
	if w := again.since(-1); len(w.Spaces) != 2 || w.Epoch != s.spaces.all.Epoch || !w.Kept {
		t.Errorf("%+v", w)
	}
	if open, closed, known := again.projects(); !known || len(open) != 1 || len(closed) != 1 {
		t.Error(open, closed, known)
	}
	ask(t, app.Client, Call{Do: "space-drop", Text: "w1"})
	eventually(t, "it is gone", func() bool {
		phone.mu.Lock()
		defer phone.mu.Unlock()
		return len(phone.w.IDs) == 1
	})
}
