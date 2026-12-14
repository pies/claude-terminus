package todo

import "maps"

// What the app keeps about each task besides its text, by its key (KeyOf): when it was first
// seen, when a session last checked whether it is done, and why it is not. It was in state.json;
// the database has it now, and the Compiler's State has it while the app runs.

// loadTasks puts what the database has about the tasks into s; false: it has nothing yet (the
// first time: s keeps what state.json had, and the next save moves it).
func (st *store) loadTasks(s *State) bool {
	rows, err := st.db.Query(`SELECT key, seen, seen_text, resolving, not_done, not_done_at FROM tasks`)
	if err != nil {
		return false
	}
	defer rows.Close()
	seen, texts, resolving, notDone := map[string]float64{}, map[string]string{}, map[string]float64{}, map[string]Entry{}
	found := false
	for rows.Next() {
		var key, text, why string
		var at, checked, whyAt float64
		if rows.Scan(&key, &at, &text, &checked, &why, &whyAt) != nil {
			continue
		}
		found = true
		if at != 0 {
			seen[key] = at
		}
		if text != "" {
			texts[key] = text
		}
		if checked != 0 {
			resolving[key] = checked
		}
		if why != "" {
			notDone[key] = Entry{Text: why, At: whyAt}
		}
	}
	if found {
		s.Seen, s.SeenText, s.Resolving, s.NotDone = seen, texts, resolving, notDone
	}
	return found
}

// saveTasks keeps what s has about the tasks, in place of what the database had.
func (st *store) saveTasks(s *State) error {
	tx, err := st.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM tasks`); err != nil {
		return err
	}
	ins, err := tx.Prepare(`INSERT INTO tasks (key, seen, seen_text, resolving, not_done, not_done_at) VALUES (?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer ins.Close()
	keys := map[string]bool{}
	for _, m := range []map[string]bool{set(s.Seen), set(s.SeenText), set(s.Resolving), set(s.NotDone)} {
		maps.Copy(keys, m)
	}
	for k := range keys {
		e := s.NotDone[k]
		if _, err := ins.Exec(k, s.Seen[k], s.SeenText[k], s.Resolving[k], e.Text, e.At); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func set[V any](m map[string]V) map[string]bool {
	out := make(map[string]bool, len(m))
	for k := range m {
		out[k] = true
	}
	return out
}
