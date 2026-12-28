package todo

import (
	"fmt"
	"os"
	"strings"
	"time"

	"claude-terminus/internal/claude"
)

// A task's session: the last one started for it from the list. The Terminus MCP gives that
// session the task's tools, and the list opens it again for the task.

// LinkSession makes session the one that works on the item with the ID.
func (t *Compiler) LinkSession(id, session string) {
	defer t.tell("LinkSession", id, session)()
	if t.store == nil || id == "" {
		return
	}
	t.store.link(id, session, time.Now().Unix())
	if it := findItem(Parse(t.Text()), id); it != nil { // read from its start
		if t.talks == nil {
			t.talks = map[string]taskTalk{}
		}
		t.talks[session] = taskTalk{0, it.Text}
	}
}

// TaskOf is the item a session works on, if it is one of this list's.
func (t *Compiler) TaskOf(session string) string {
	if t.store == nil || session == "" {
		return ""
	}
	return t.store.taskOf(session)
}

// SessionOf is the session that works on the item with the ID, if any.
func (t *Compiler) SessionOf(id string) string {
	if t.store == nil || id == "" {
		return ""
	}
	return t.store.sessionOf(id)
}

// When a task's session finishes a turn without changing the task itself, a quick call gives
// the task new details from what was said: the status and the next step; and ticks it when
// what was said shows it is finished.

const taskPrompt = `You keep one task of a to-do list up to date. The message has the task, as "title | details", then what was said since its details were last written, in the Claude Code session that works on it. Answer with one line and nothing else: the task's new details; or SAME when what was said doesn't change them; or DONE: and the final details, only when what was said shows the whole task is finished, with nothing left to do for it (not when one step of it is done, or it waits for a review, a merge or a release). The details are the status and what matters next, at most about 20 words, plain and lower-key, in short phrases joined by ";", starting with a capital letter. Leave out Jira keys and links: the app keeps them.`

// taskTalk is how far a task's session was read, and the task's text then, by session.
type taskTalk struct {
	offset int64
	text   string
}

// TaskSessionIdle is called when a session has finished a turn.
func (t *Compiler) TaskSessionIdle(session string) {
	if t.IsCopy() || t.store == nil || t.check() {
		return
	}
	id := t.store.taskOf(session)
	path := claude.FindTranscript(session)
	if id == "" || path == "" {
		return
	}
	if t.talks == nil {
		t.talks = map[string]taskTalk{}
	}
	last := t.talks[session]
	said, end, err := claude.Talk(path, last.offset)
	if err != nil {
		return
	}
	it := findItem(Parse(t.Text()), id)
	if it == nil || it.Done || len(it.Children) > 0 { // a theme's session: its tasks are its own
		return
	}
	t.talks[session] = taskTalk{end, it.Text}
	if last.text != "" && last.text != it.Text || len(said) == 0 {
		return // the session (or an update) wrote the task itself
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Task: %s\n\n", it.Text)
	for _, s := range said {
		who := "Claude"
		if s.User {
			who = "User"
		}
		fmt.Fprintf(&b, "%s: %s\n", who, clip(s.Text, 1500))
	}
	message := b.String()
	if r := []rune(message); len(r) > perSession {
		message = "Task: " + it.Text + "\n\n[…] " + string(r[len(r)-perSession:])
	}
	go func() {
		said, err := t.quick(taskPrompt, message)
		t.Post(func() {
			if err != nil {
				fmt.Fprintln(os.Stderr, "claude-terminus: To Do task update:", err)
				return
			}
			t.setDetails(session, id, it.Text, said)
		})
	}()
}

// setDetails puts new details into a task, if it is as it was when they were asked for.
func (t *Compiler) setDetails(session, id, was, said string) {
	details := strings.TrimSpace(strings.Trim(strings.TrimSpace(said), `"`))
	done := false
	if rest, ok := strings.CutPrefix(details, "DONE:"); ok {
		details, done = strings.TrimSpace(rest), true
	} else if details == "DONE" {
		details, done = "", true
	}
	if details == "" && !done || strings.EqualFold(details, "same") || strings.Contains(details, "\n") {
		return
	}
	text := t.Text()
	if it := findItem(Parse(text), id); it == nil || it.Text != was || t.busy {
		return // changed meanwhile, or an update is on: that one has the news
	}
	line := was // DONE alone: it is only ticked
	if details != "" {
		title, old := Split(was)
		refs := append(Key.FindAllString(old, -1), MR.FindAllString(old, -1)...)
		line = title + " | " + details
		if len(refs) > 0 {
			line += " - " + strings.Join(refs, " ")
		}
	}
	changed, ok := changeItem(text, id, func(mark, _ string) (string, string) {
		if done {
			mark = "+"
		}
		return mark, line
	})
	if !ok {
		return
	}
	t.backup(text)
	t.store.as("session:"+session, func() { t.write(changed) })
	t.talks[session] = taskTalk{t.talks[session].offset, line}
}

// findItem is the item with the ID, among items and theirs.
func findItem(items []*Item, id string) *Item {
	for _, it := range items {
		if it.ID == id {
			return it
		}
		if f := findItem(it.Children, id); f != nil {
			return f
		}
	}
	return nil
}

// MCPActivity is what the Terminus MCP of sessions did with the list since a time.
func (t *Compiler) MCPActivity(since time.Time) MCPActivity {
	if t.store == nil {
		return MCPActivity{}
	}
	return t.store.activity(since)
}
