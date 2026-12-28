package todo

import (
	"errors"
	"time"
)

// "Not now" puts a task back until the next morning: What's Next lists it apart until then, or
// until what it waits for happens. Its place in the list, its kind and its age stay.

const notNowSchema = `
-- The tasks the user put back with Not Now (see notnow.go).
CREATE TABLE IF NOT EXISTS notnow (
	item  TEXT PRIMARY KEY,
	since INTEGER NOT NULL, -- Unix seconds
	until INTEGER NOT NULL
);`

const morning = 4 // o'clock: what is put back late in the evening, or in the night, is for the day after

// nextMorning is when a task put back at a time returns.
func nextMorning(now time.Time) time.Time {
	at := time.Date(now.Year(), now.Month(), now.Day(), morning, 0, 0, 0, now.Location())
	if !at.After(now) {
		at = time.Date(now.Year(), now.Month(), now.Day()+1, morning, 0, 0, 0, now.Location())
	}
	return at
}

// NotNow are the IDs of the tasks that are put back at a time.
func (t *Compiler) NotNow(now time.Time) map[string]bool {
	out := map[string]bool{}
	if t.store == nil {
		return out
	}
	events := t.Events() // before the query: the database has one connection
	rows, err := t.store.db.Query(`SELECT item, since FROM notnow WHERE until > ?`, now.Unix())
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var item string
		var since int64
		rows.Scan(&item, &since)
		if e, ok := events[item]; ok && !e.Waiting() && e.Happened.Unix() > since {
			continue // it can go on
		}
		out[item] = true
	}
	return out
}

// SetNotNow puts a task back until the next morning, or takes it up again.
func (t *Compiler) SetNotNow(id string, on bool, now time.Time) error {
	defer t.tell("SetNotNow", id, on, now)()
	if t.store == nil || id == "" {
		return errors.New("no such task")
	}
	t.store.db.Exec(`DELETE FROM notnow WHERE item = ? OR until <= ?`, id, now.Unix())
	if on {
		if _, err := t.store.db.Exec(`INSERT INTO notnow (item, since, until) VALUES (?, ?, ?)`, id, now.Unix(), nextMorning(now).Unix()); err != nil {
			return err
		}
	}
	t.version++
	t.Changed()
	return nil
}
