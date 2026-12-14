package todo

import "errors"

// Where a task came from: the person who asked for it and how ("from Marek via Slack").
// Sessions set it with the Terminus MCP; the list shows it under the task.

// Origin is who a task is from, through what, and where that is (a link).
type Origin struct {
	Who, Via, Link string
}

// Label is what the task shows of it.
func (o Origin) Label() string {
	switch {
	case o.Who != "" && o.Via != "":
		return "from " + o.Who + " via " + o.Via
	case o.Who != "":
		return "from " + o.Who
	case o.Via != "":
		return "via " + o.Via
	case o.Link != "":
		return "from elsewhere"
	}
	return ""
}

func (s *store) setOrigin(item string, o Origin) error {
	if s.origins()[item] == o {
		return nil
	}
	if o.Who == "" && o.Via == "" && o.Link == "" {
		_, err := s.db.Exec(`DELETE FROM origins WHERE item = ?`, item)
		if err == nil {
			s.logged(item, "where it came from: taken away")
		}
		return err
	}
	_, err := s.db.Exec(`INSERT OR REPLACE INTO origins (item, who, via, link) VALUES (?, ?, ?, ?)`, item, o.Who, o.Via, o.Link)
	if err == nil {
		what := o.Label()
		if o.Link != "" {
			what += " (" + o.Link + ")"
		}
		s.logged(item, what)
	}
	return err
}

func (s *store) origins() map[string]Origin {
	out := map[string]Origin{}
	rows, err := s.db.Query(`SELECT item, who, via, link FROM origins`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var item string
		var o Origin
		rows.Scan(&item, &o.Who, &o.Via, &o.Link)
		out[item] = o
	}
	return out
}

// Origins are where the list's tasks came from, by the tasks' IDs.
func (t *Compiler) Origins() map[string]Origin {
	if t.store == nil {
		return nil
	}
	return t.store.origins()
}

// SetOrigin says who a task is from and through what; both empty: nothing.
func (t *Compiler) SetOrigin(id string, o Origin) error {
	if t.store == nil {
		return errors.New("no list")
	}
	if err := t.store.setOrigin(id, o); err != nil {
		return err
	}
	t.version++ // the list sees the change at once
	t.Changed()
	return nil
}

// History is what happened to an item, the oldest first.
func (t *Compiler) History(id string) []Change {
	if t.store == nil {
		return nil
	}
	return t.store.history(id)
}
