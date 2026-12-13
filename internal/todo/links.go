package todo

import "time"

// A task's session: the last one started for it from the list. The Terminus MCP gives that
// session the task's tools, and the list opens it again for the task.

// LinkSession makes session the one that works on the item with the ID.
func (t *Compiler) LinkSession(id, session string) {
	if t.store != nil && id != "" {
		t.store.link(id, session, time.Now().Unix())
	}
}

// SessionOf is the session that works on the item with the ID, if any.
func (t *Compiler) SessionOf(id string) string {
	if t.store == nil || id == "" {
		return ""
	}
	return t.store.sessionOf(id)
}
