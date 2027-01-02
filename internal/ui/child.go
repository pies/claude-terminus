package ui

import (
	"fmt"
	"slices"

	"terminus/internal/server"
)

// A child session works beside a main one, in one group with it. In a Git repository it has a worktree
// and a branch of its own, which the main session merges when the child asks it to (the server's
// worktree.go). What became of the branch is in the bar at the top of the child.

// newChild starts one, with this session's account and model. From a child, it is another one of its
// main session.
func (c *Conversation) newChild() {
	from := c // it is the one that shows
	if p := c.parent(); p != nil {
		c = p
	}
	if c.closed || c.pane == nil || c.branching {
		return
	}
	c.branching = true
	after(700, func() bool { // a big repository takes a moment
		if c.branching && !from.closed {
			from.hint("Making a worktree for the child session…", 60000)
		}
		return false
	})
	c.askServer(server.Call{Do: "tree-new", Text: c.S.Cwd, Key: c.S.ID}, func(r *server.Reply, err error) {
		c.branching = false
		if !from.closed {
			from.hint("", 1)
		}
		if c.closed || c.pane == nil {
			return
		}
		cwd, hint := c.S.Cwd, ""
		switch {
		case err != nil:
			hint = "No worktree of its own, it shares the main session's folder: " + err.Error()
		case r.Tree == nil:
			hint = "No commit to branch from here: it shares the main session's folder"
		default:
			cwd = r.Tree.Cwd
			if r.Tree.MainDirty {
				hint = "The main session's uncommitted changes aren't here"
			}
		}
		n := NewConversation(newID(), cwd, c.Account, c.model, false)
		n.S.Mode, n.effort, n.dirs = c.S.Mode, c.effort, slices.Clone(c.dirs)
		n.bar.update()
		if c.computer != nil {
			n.elsewhere(c.computer)
		}
		if err == nil {
			n.tree = r.Tree
		}
		c.putChild(n)
		n.sideBar.update()
		if hint != "" {
			n.hint(hint, 12000)
		}
	})
}

// askServer asks the server of the session's computer; done is called in the main loop.
func (c *Conversation) askServer(call server.Call, done func(*server.Reply, error)) {
	l := &theApp.link
	if c.computer != nil {
		l = &c.computer.link
	}
	go func() {
		r, err := l.ask(call)
		idle(func() { done(r, err) })
	}()
}

// ownTree is whether it is a child session in its own worktree.
func (c *Conversation) ownTree() bool { return c.side == nil && server.ChildFolder(c.S.Cwd) }

// lookTree finds out how its branch is, for the bar.
func (c *Conversation) lookTree() {
	if !c.ownTree() || c.closed || theApp == nil {
		return
	}
	c.askServer(server.Call{Do: "tree", Text: c.S.Cwd}, func(r *server.Reply, err error) {
		if c.closed {
			return
		}
		if c.tree = nil; err == nil {
			c.tree = r.Tree
		}
		c.sideBar.update()
	})
}

// treesMoved looks at the branches that show: another session may have merged them in its turn.
func (c *Conversation) treesMoved() {
	c.lookTree()
	for o := range theApp.conversations() {
		if o != c && o.tree != nil && o.Mapped() {
			o.lookTree()
		}
	}
}

// parent is the tab of a child's main session; nil: it is closed, or the child was taken out of its group.
func (c *Conversation) parent() *Conversation {
	if c.tree != nil && c.tree.Main != "" {
		if o := theApp.session(c.tree.Main); o != nil {
			return o
		}
	}
	if g := c.inGroup(); g != nil && c.pane != nil {
		for _, t := range c.pane.tabs() {
			if t.inGroup() == g {
				if o, ok := t.(*Conversation); ok && o != c {
					return o
				}
				return nil
			}
		}
	}
	return nil
}

const mergePrompt = "Commit your work on this branch, then ask the main session to merge it."

// askMerge asks the main session to merge the branch. What is not committed yet is for the child to commit.
func (c *Conversation) askMerge() {
	c.askServer(server.Call{Do: "tree", Text: c.S.Cwd}, func(r *server.Reply, err error) {
		switch {
		case c.closed:
			return
		case err != nil:
			c.Note(err.Error(), true)
			return
		}
		c.tree = r.Tree
		c.sideBar.update()
		if r.Tree.Dirty || c.Working() {
			if c.far == nil || c.loading {
				c.hint("The session is still starting", 2000)
				return
			}
			c.stick = true
			c.S.Prompt(mergePrompt, nil)
			return
		}
		c.askServer(server.Call{Do: "tree-ask", Key: c.S.ID}, func(r *server.Reply, err error) {
			if c.closed {
				return
			}
			if err != nil {
				c.Note(err.Error(), true)
			} else {
				c.hint(r.Text, 6000)
			}
			c.lookTree()
		})
	})
}

// treeText is what the bar says of the branch.
func treeText(t *server.Tree) string {
	name := t.Branch
	if name == "" {
		name = "no branch"
	}
	switch {
	case t.Asked:
		return name + " · the main session will be asked to merge it"
	case t.Dirty && t.Ahead > 0:
		return name + " · " + commits(t.Ahead) + " to merge, and uncommitted changes"
	case t.Dirty:
		return name + " · uncommitted changes"
	case t.Ahead > 0:
		return name + " · " + commits(t.Ahead) + " to merge"
	}
	return name + " · nothing to merge"
}

func commits(n int) string {
	if n == 1 {
		return "1 commit"
	}
	return fmt.Sprintf("%d commits", n)
}

// endTree removes the worktree of a closed child, if all of it is merged. wait is until it has ended.
func (w *Window) endTree(c *Conversation, wait func()) {
	if !c.ownTree() {
		return
	}
	for o := range theApp.conversations() { // one that was not shown yet is not open in the server
		if o != c && !o.closed && o.computer == c.computer && o.S.Cwd == c.S.Cwd {
			return
		}
	}
	go func() {
		wait()
		idle(func() {
			c.askServer(server.Call{Do: "tree-end", Text: c.S.Cwd}, func(r *server.Reply, err error) {
				if text := treeLeft(r, err); text != "" {
					w.toast(text)
				}
			})
		})
	}()
}

// treeLeft says what stays of a closed child; "": nothing.
func treeLeft(r *server.Reply, err error) string {
	switch {
	case err != nil:
		return "The child's worktree stays: " + err.Error()
	case r.Tree == nil || r.Tree.Gone:
		return ""
	case r.Tree.Ahead > 0:
		return fmt.Sprintf("Branch %s stays: %s not merged", r.Tree.Branch, commits(r.Tree.Ahead))
	case r.Tree.Dirty:
		return "The child's worktree stays: it has uncommitted changes"
	}
	return ""
}
