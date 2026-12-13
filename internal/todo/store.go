package todo

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

// The list is kept in a SQLite database of its own, in the list's state folder: a row for each
// item, under the item that holds it. The rest of the app, and Claude, see it as text (see Parse
// and render); the database takes the text apart by the items' IDs.

const storeSchema = `
CREATE TABLE IF NOT EXISTS items (
	id     TEXT PRIMARY KEY,  -- what the app knows it by (the " ^k3f9" of its line)
	parent TEXT NOT NULL,     -- the item that holds it; "" for a theme or a task without one
	pos    INTEGER NOT NULL,  -- its place among those under the same item
	done   INTEGER NOT NULL,
	text   TEXT NOT NULL      -- "title | details", Jira keys and links
);

-- The session that works on an item: the last one started for it from the list.
CREATE TABLE IF NOT EXISTS sessions (
	item    TEXT PRIMARY KEY,
	session TEXT NOT NULL,
	at      INTEGER NOT NULL  -- when it started, Unix seconds
);`

type store struct {
	db   *sql.DB
	seen int64 // data_version when it was last read or written here
}

func openStore(path string) (*store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(storeSchema); err != nil {
		db.Close()
		return nil, err
	}
	st := &store{db: db}
	st.seen, _ = st.version()
	return st, nil
}

type row struct {
	id, parent, text string
	pos              int
	done             bool
}

// load is the list as text.
func (s *store) load() (string, error) {
	rows, err := s.db.Query(`SELECT id, parent, pos, done, text FROM items ORDER BY parent, pos`)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	under := map[string][]row{}
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.parent, &r.pos, &r.done, &r.text); err != nil {
			return "", err
		}
		under[r.parent] = append(under[r.parent], r)
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	return render(under), nil
}

// render writes the items out as the list's text: two spaces of indent for each level, "+" for
// one that is done, its ID at the end, a blank line before each top-level item.
func render(under map[string][]row) string {
	var b strings.Builder
	seen := map[string]bool{}
	var walk func(parent string, depth int)
	walk = func(parent string, depth int) {
		for _, r := range under[parent] {
			if seen[r.id] {
				continue
			}
			seen[r.id] = true
			if depth == 0 && b.Len() > 0 {
				b.WriteString("\n")
			}
			mark := "-"
			if r.done {
				mark = "+"
			}
			fmt.Fprintf(&b, "%s%s %s%s\n", strings.Repeat("  ", depth), mark, r.text, idTail(r.id))
			walk(r.id, depth+1)
		}
	}
	walk("", 0)
	return b.String()
}

// save replaces what is kept with the list in text, every item of which has an ID.
func (s *store) save(text string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM items`); err != nil {
		return err
	}
	ins, err := tx.Prepare(`INSERT OR REPLACE INTO items (id, parent, pos, done, text) VALUES (?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer ins.Close()
	var walk func(items []*Item, parent string) error
	walk = func(items []*Item, parent string) error {
		for pos, it := range items {
			if it.ID == "" {
				return fmt.Errorf("an item without an ID: %.60s", it.Text)
			}
			if _, err := ins.Exec(it.ID, parent, pos, it.Done, it.Text); err != nil {
				return err
			}
			if err := walk(it.Children, it.ID); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(Parse(text), ""); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *store) close() { s.db.Close() }

// version changes when another process ("terminus todo", or a session's Terminus MCP) changes the list.
func (s *store) version() (int64, error) {
	var v int64
	err := s.db.QueryRow(`PRAGMA data_version`).Scan(&v)
	return v, err
}

// changed says whether another process changed the list since it was last read here.
func (s *store) changed() bool {
	v, err := s.version()
	if err != nil || v == s.seen {
		return false
	}
	s.seen = v
	return true
}

// link makes session the one that works on item.
func (s *store) link(item, session string, at int64) error {
	_, err := s.db.Exec(`INSERT INTO sessions (item, session, at) VALUES (?, ?, ?)
		ON CONFLICT (item) DO UPDATE SET session = excluded.session, at = excluded.at`, item, session, at)
	return err
}

// sessionOf is the session that works on item, if any.
func (s *store) sessionOf(item string) string {
	var id string
	s.db.QueryRow(`SELECT session FROM sessions WHERE item = ?`, item).Scan(&id)
	return id
}

// taskOf is the item a session works on, if any.
func (s *store) taskOf(session string) string {
	var id string
	s.db.QueryRow(`SELECT item FROM sessions WHERE session = ? ORDER BY at DESC LIMIT 1`, session).Scan(&id)
	return id
}
