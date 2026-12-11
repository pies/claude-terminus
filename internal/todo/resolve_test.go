package todo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestResolve(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	target := filepath.Join(dir, "claude.md")
	text := "- Shop ^aaaa\n  - fix totals | merged - ABC-1 - https://gitlab.com/x/shop/-/merge_requests/7 ^bbbb\n" +
		"  - fix tax - ABC-2 - https://gitlab.com/x/shop/-/merge_requests/8 ^cccc\n" +
		"  - fix logo - ABC-3 - https://gitlab.com/x/shop/-/merge_requests/9 ^dddd\n"
	os.WriteFile(target, []byte(text), 0o644)
	c := NewCompiler(&Config{Target: target, NotMine: []string{"QA"}})
	c.Changed, c.Post, c.After = func() {}, func(f func()) { f() }, func(time.Duration, func()) {}
	c.State.MRs = map[string]MergeRequest{"x/shop!7": {State: "merged"}, "x/shop!8": {State: "opened"}, "x/shop!9": {State: "merged"}}
	c.State.Jira = map[string][3]string{"ABC-1": {"QA"}, "ABC-3": {"In Progress"}}
	now := time.Now()
	q, ok := c.NextResolve(now)
	if !ok || q.ID != "resolve:^bbbb" || q.About != "fix totals" || !strings.Contains(q.Prompt, "ABC-1") || !strings.Contains(q.Prompt, "merge_requests/7") {
		t.Fatalf("%v %+v", ok, q)
	}
	c.StartCheck(q, "s1")
	if _, ok := c.NextResolve(now); ok {
		t.Error("two at a time")
	}
	c.SetCheck("s1", "done", "Not done. It is on stage only.")
	if strings.Contains(c.Text(), "+ fix totals") {
		t.Error("ticked when not done")
	}
	task := Parse(c.Text())[0].Children[0]
	if why, _ := c.NotDoneWhy(task); why != "It is on stage only." {
		t.Errorf("why: %q", why)
	}
	if _, ok := c.NextResolve(now.Add(time.Hour)); ok {
		t.Error("checked again within a day; or one with an open MR or a Jira task in progress")
	}
	q, _ = c.NextResolve(now.Add(25 * time.Hour))
	c.StartCheck(q, "s2")
	c.SetCheck("s2", "done", "Done. Deployed in 1.4.0, logs clean, Jira is QA.")
	if !strings.Contains(c.Text(), "  + fix totals") || len(c.State.Ticked) != 1 {
		t.Errorf("not ticked: %q", c.Text())
	}
	if len(c.State.NotDone) != 0 {
		t.Errorf("still says why not: %v", c.State.NotDone)
	}
}
