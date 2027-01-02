package ui

import (
	"errors"
	"testing"

	"terminus/internal/server"
)

func TestTreeText(t *testing.T) {
	for _, c := range []struct {
		tree server.Tree
		bar  string
		left string // once it is closed
	}{
		{server.Tree{Branch: "b"}, "b · nothing to merge", ""},
		{server.Tree{Branch: "b", Ahead: 1}, "b · 1 commit to merge", "Branch b stays: 1 commit not merged"},
		{server.Tree{Branch: "b", Ahead: 2, Dirty: true}, "b · 2 commits to merge, and uncommitted changes", "Branch b stays: 2 commits not merged"},
		{server.Tree{Dirty: true}, "no branch · uncommitted changes", "The child's worktree stays: it has uncommitted changes"},
		{server.Tree{Branch: "b", Ahead: 2, Asked: true}, "b · the main session will be asked to merge it", "Branch b stays: 2 commits not merged"},
		{server.Tree{Branch: "b", Gone: true}, "b · nothing to merge", ""},
	} {
		if got := treeText(&c.tree); got != c.bar {
			t.Errorf("%+v: %q", c.tree, got)
		}
		if got := treeLeft(&server.Reply{Tree: &c.tree}, nil); got != c.left {
			t.Errorf("%+v: %q", c.tree, got)
		}
	}
	if treeLeft(nil, errors.New("x")) == "" {
		t.Error("an error is not told")
	}
}
