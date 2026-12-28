package todo

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// A task that names a Jira task and merge requests may be done without the user knowing yet.
// What the app knows itself comes first: all its merge requests are merged, and its Jira tasks
// are past the user's part (or no longer in the user's list). Only then a session checks, without
// asking, whether the change is deployed and works, and the Jira task's state; when it is done,
// the app ticks the task. One at a time, and each task at most once a day.

const (
	resolveID    = "resolve:" // what a check's ID starts with
	resolveAgain = 24 * time.Hour
)

var resolvePrompt = `A task on my to-do list may be finished: %q.
It names %s. Find out whether it is really done:
1. The merge requests are merged.
2. Their change is deployed to production: use the tools you have for it (a changelog or deployment tool, GitLab pipelines and tags, Argo CD or Kubernetes) and check that the last production deployment has the merge commits.
3. It works there: test it as far as read-only means allow (logs, metrics, a request that changes nothing). Don't send anything that would change data or place an order.
4. The Jira task is in a done state: done, closed, resolved or released, or handed to the tester.
Start the Result line with "Done." only when all four hold, else with "Not done.", then what is missing in at most 10 words.`

// NextResolve is the next task that a session should check is done, as a question for it; false
// if there is none now.
func (t *Compiler) NextResolve(now time.Time) (Question, bool) {
	if t.paused || t.Other != nil && t.Other() || len(t.State.MRs) == 0 {
		return Question{}, false
	}
	for _, c := range t.State.Checks {
		if strings.HasPrefix(c.ID, resolveID) && !c.Over() {
			return Question{}, false // one at a time
		}
	}
	var found *Item
	foreign := t.foreign()
	var walk func([]*Item)
	walk = func(items []*Item) {
		for _, it := range items {
			if found != nil {
				return
			}
			if foreign[it.ID] == "" && t.resolvable(it, now) {
				found = it
				return
			}
			walk(it.Children)
		}
	}
	walk(Parse(t.Text()))
	if found == nil {
		return Question{}, false
	}
	return t.ResolveNow(found, now), true
}

// CanResolve: a task that the check can look into, one that names a Jira task or an MR.
func CanResolve(it *Item) bool {
	return !it.Done && (Key.MatchString(it.Text) || MR.MatchString(it.Text))
}

// ResolveNow is the question for a session that checks whether a task is done.
func (t *Compiler) ResolveNow(it *Item, now time.Time) Question {
	key := KeyOf(it)
	if t.State.Resolving == nil {
		t.State.Resolving = map[string]float64{}
	}
	t.State.Resolving[key] = stamp(now)
	t.save()
	var names []string
	if keys := Key.FindAllString(it.Text, -1); len(keys) > 0 {
		names = append(names, "the Jira task "+strings.Join(keys, ", "))
	}
	if links := MR.FindAllString(it.Text, -1); len(links) > 0 {
		names = append(names, "the merge requests "+strings.Join(links, " "))
	}
	title, _ := Split(it.Text)
	return Question{ID: resolveID + key, Kind: "run", About: title, Label: "Check If It's Done",
		Text:   "Is it deployed, working and done in Jira?",
		Prompt: fmt.Sprintf(resolvePrompt, it.Text, strings.Join(names, " and "))}
}

// resolvable: an open task with a Jira key and merge requests, all merged, not checked lately.
func (t *Compiler) resolvable(it *Item, now time.Time) bool {
	refs := linksOf(it.Text)
	if it.Done || len(refs) == 0 || !Key.MatchString(it.Text) {
		return false
	}
	for r := range refs {
		if t.State.MRs[r].State != "merged" {
			return false
		}
	}
	for _, k := range Key.FindAllString(it.Text, -1) {
		if !t.jiraPast(k) {
			return false
		}
	}
	at, ok := t.State.Resolving[KeyOf(it)]
	return !ok || now.Sub(time.Unix(int64(at), 0)) >= resolveAgain
}

// Checking: a session checks now whether the task is done (or waits for the user).
func (t *Compiler) Checking(it *Item) bool {
	id := resolveID + KeyOf(it)
	return slices.ContainsFunc(t.State.Checks, func(c Check) bool { return c.ID == id && !c.Over() })
}

// IsResolve: a check the app started by itself, to find out whether a task is done.
func (c *Check) IsResolve() bool { return strings.HasPrefix(c.ID, resolveID) }

var notDoneRE = regexp.MustCompile(`(?i)^[\s*_]*not done[\s*_]*[.:,-]?[\s*_]*`)

// NotDoneWhy is why a task that was checked is not done yet, and when it was checked; "" if it
// wasn't, or is done.
func (t *Compiler) NotDoneWhy(it *Item) (string, time.Time) {
	e, ok := t.State.NotDone[KeyOf(it)]
	if !ok || it.Done {
		return "", time.Time{}
	}
	return e.Text, e.Time()
}

// resolved ticks the task a check found done, or notes why it is not.
func (t *Compiler) resolved(c *Check) {
	key, ok := strings.CutPrefix(c.ID, resolveID)
	if !ok {
		return
	}
	if !strings.HasPrefix(strings.TrimLeft(c.Result, " *_"), "Done") {
		if t.State.NotDone == nil {
			t.State.NotDone = map[string]Entry{}
		}
		why := strings.TrimSpace(notDoneRE.ReplaceAllString(c.Result, ""))
		t.State.NotDone[key] = Entry{Text: cmp.Or(why, c.Result), At: c.At}
		return
	}
	delete(t.State.NotDone, key)
	for _, theme := range Parse(t.Text()) {
		var walk func([]*Item) *Item
		walk = func(items []*Item) *Item {
			for _, it := range items {
				if KeyOf(it) == key {
					return it
				}
				if f := walk(it.Children); f != nil {
					return f
				}
			}
			return nil
		}
		if it := walk([]*Item{theme}); it != nil && !it.Done && it != theme {
			if t.store != nil {
				t.store.as("check", func() { t.Toggle(it, theme.Text) })
			} else {
				t.Toggle(it, theme.Text)
			}
			return
		}
	}
}

// jiraPast: a Jira task is past the user's part (with the tester, released, done), or not in the
// user's list, which the session then looks into.
func (t *Compiler) jiraPast(key string) bool {
	if i := slices.IndexFunc(t.Issues, func(i Issue) bool { return i.Key == key }); i >= 0 {
		return t.Stage(t.Issues[i]) == "done"
	}
	if j, ok := t.State.Jira[key]; ok {
		return slices.ContainsFunc(t.NotMine, func(s string) bool { return strings.EqualFold(s, j[0]) })
	}
	return true
}
