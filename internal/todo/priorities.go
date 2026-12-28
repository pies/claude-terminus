package todo

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// A task or a theme can have a priority, P1 (the most urgent) to P5; most have none.

// ParsePriority reads "P2", "p2" or "2"; "" (or "none") is none, 0.
func ParsePriority(text string) (int, error) {
	text = strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(text)), "P")
	if text == "" || text == "NONE" || text == "0" {
		return 0, nil
	}
	p, err := strconv.Atoi(text)
	if err != nil || p < 1 || p > 5 {
		return 0, fmt.Errorf("%q is not a priority: give P1 (the most urgent) to P5, or nothing", text)
	}
	return p, nil
}

func (s *store) setPriority(item string, p int) error {
	if s.priorities()[item] == p {
		return nil
	}
	var err error
	if p == 0 {
		_, err = s.db.Exec(`DELETE FROM priorities WHERE item = ?`, item)
	} else {
		_, err = s.db.Exec(`INSERT OR REPLACE INTO priorities (item, p) VALUES (?, ?)`, item, p)
	}
	if err == nil {
		what := "no priority"
		if p > 0 {
			what = fmt.Sprintf("priority P%d", p)
		}
		s.logged(item, what)
	}
	return err
}

func (s *store) priorities() map[string]int {
	out := map[string]int{}
	rows, err := s.db.Query(`SELECT item, p FROM priorities`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var item string
		var p int
		rows.Scan(&item, &p)
		out[item] = p
	}
	return out
}

// Priorities are the items' priorities, 1 to 5, by their IDs; an item without one isn't there.
func (t *Compiler) Priorities() map[string]int {
	if t.store == nil {
		return nil
	}
	return t.store.priorities()
}

// SetPriority gives an item a priority, 1 to 5; 0 takes it away.
func (t *Compiler) SetPriority(id string, p int) error {
	defer t.tell("SetPriority", id, p)()
	if t.store == nil {
		return errors.New("no list")
	}
	if p < 0 || p > 5 {
		return errors.New("a priority is 1 to 5")
	}
	if err := t.store.setPriority(id, p); err != nil {
		return err
	}
	t.version++
	t.Changed()
	return nil
}
