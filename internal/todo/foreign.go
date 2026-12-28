package todo

import "time"

// Tasks that a session on another computer wrote (its Terminus MCP works on this list). A check has
// Claude act on a task's text here, with the logins of this computer and with nobody watching. So
// such a task is checked only once the user has allowed it, as it is then: after another change from
// there, they are asked again.

const foreignSchema = `
CREATE TABLE IF NOT EXISTS foreigns (
	item     TEXT PRIMARY KEY,
	computer TEXT NOT NULL  -- that wrote it last
);`

func (s *store) setForeign(item, computer string) {
	if computer != "" {
		s.db.Exec(`INSERT OR REPLACE INTO foreigns (item, computer) VALUES (?, ?)`, item, computer)
	}
}

// foreign is the computer that wrote each such task.
func (s *store) foreign() map[string]string {
	out := map[string]string{}
	rows, err := s.db.Query(`SELECT item, computer FROM foreigns`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var item, computer string
		if rows.Scan(&item, &computer) == nil {
			out[item] = computer
		}
	}
	return out
}

func (t *Compiler) foreign() map[string]string {
	if t.store == nil {
		return nil
	}
	return t.store.foreign()
}

// ForeignCheck is a check that waits for the user's leave.
type ForeignCheck struct{ Item, Title, What, Computer string }

// ForeignChecks are those that would run now.
func (t *Compiler) ForeignChecks(now time.Time) (out []ForeignCheck) {
	foreign := t.foreign()
	if len(foreign) == 0 || t.paused || t.Other != nil && t.Other() {
		return nil
	}
	events := t.store.events()
	var walk func([]*Item)
	walk = func(items []*Item) {
		for _, it := range items {
			if from := foreign[it.ID]; from != "" && !it.Done {
				title, _ := Split(it.Text)
				e, waits := events[it.ID]
				if waits = waits && e.Waiting() && e.ToCheck() && e.ready(now); waits {
					out = append(out, ForeignCheck{it.ID, title, e.Label(), from})
				} else if t.resolvable(it, now) {
					out = append(out, ForeignCheck{it.ID, title, "", from})
				}
			}
			walk(it.Children)
		}
	}
	walk(Parse(t.Text()))
	return out
}

// AllowForeign: the task can be checked like the user's own.
func (t *Compiler) AllowForeign(item string) {
	if t.store != nil {
		t.store.db.Exec(`DELETE FROM foreigns WHERE item = ?`, item)
	}
}
