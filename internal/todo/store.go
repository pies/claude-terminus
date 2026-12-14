package todo

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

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
);

-- The Terminus MCP servers of sessions (one process each), and the calls of their tools.
CREATE TABLE IF NOT EXISTS mcp_servers (
	pid     INTEGER PRIMARY KEY,
	session TEXT NOT NULL,
	started INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS mcp_calls (
	at      INTEGER NOT NULL,
	session TEXT NOT NULL,
	tool    TEXT NOT NULL,
	item    TEXT NOT NULL,  -- the item's ID, if it was about one
	what    TEXT NOT NULL   -- the item's title, or what was added
);

-- What a task waits for: a time, or something a check finds out (a deploy).
CREATE TABLE IF NOT EXISTS events (
	item     TEXT PRIMARY KEY,
	at       INTEGER NOT NULL,  -- the time it waits for, Unix seconds; 0: none
	what     TEXT NOT NULL,     -- what it waits for, for a check ("odyssey-go 1.10.0 on prod")
	since    INTEGER NOT NULL,  -- when it was set
	checked  INTEGER NOT NULL,  -- when a check last looked; 0: never
	happened INTEGER NOT NULL,  -- when it happened; 0: not yet
	note     TEXT NOT NULL,     -- what the last check found
	after    TEXT NOT NULL DEFAULT ''  -- the ID of a task that has to be done first; "": none
);

-- Where a task came from: who asked for it, and how ("from Marek via Slack").
CREATE TABLE IF NOT EXISTS origins (
	item TEXT PRIMARY KEY,
	who  TEXT NOT NULL,  -- the person; "": not known
	via  TEXT NOT NULL,  -- the source: Slack, email, Jira, a meeting; "": not known
	link TEXT NOT NULL DEFAULT ''  -- where it came from: the Slack message, the email
);`

// What older databases need to be like the schema; each fails harmlessly once it was done.
var storeMigrations = []string{
	`ALTER TABLE origins ADD COLUMN link TEXT NOT NULL DEFAULT ''`,
	`ALTER TABLE events ADD COLUMN after TEXT NOT NULL DEFAULT ''`,
}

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
	for _, m := range storeMigrations {
		db.Exec(m)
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

func (s *store) serverStarted(pid int, session string) {
	s.db.Exec(`INSERT OR REPLACE INTO mcp_servers (pid, session, started) VALUES (?, ?, ?)`, pid, session, time.Now().Unix())
}

func (s *store) serverEnded(pid int) { s.db.Exec(`DELETE FROM mcp_servers WHERE pid = ?`, pid) }

// called keeps a call of a tool, and the last 500.
func (s *store) called(session, tool, item, what string) {
	s.db.Exec(`INSERT INTO mcp_calls (at, session, tool, item, what) VALUES (?, ?, ?, ?, ?)`, time.Now().Unix(), session, tool, item, what)
	s.db.Exec(`DELETE FROM mcp_calls WHERE rowid <= (SELECT max(rowid) FROM mcp_calls) - 500`)
}

// MCPCall is a call of a Terminus MCP tool.
type MCPCall struct {
	At                        time.Time
	Session, Tool, Item, What string
}

// MCPActivity is what the Terminus MCP did with a list: the sessions whose server is running
// now, and the calls since a time, the last first.
type MCPActivity struct {
	Sessions []string
	Calls    []MCPCall
}

func (s *store) activity(since time.Time) (a MCPActivity) {
	rows, err := s.db.Query(`SELECT pid, session FROM mcp_servers ORDER BY started`)
	if err == nil {
		var gone []int
		for rows.Next() {
			var pid int
			var session string
			rows.Scan(&pid, &session)
			if alive(pid) {
				a.Sessions = append(a.Sessions, session)
			} else {
				gone = append(gone, pid)
			}
		}
		rows.Close()
		for _, pid := range gone { // a server that was killed
			s.serverEnded(pid)
		}
	}
	rows, err = s.db.Query(`SELECT at, session, tool, item, what FROM mcp_calls WHERE at >= ? ORDER BY rowid DESC`, since.Unix())
	if err != nil {
		return a
	}
	defer rows.Close()
	for rows.Next() {
		var c MCPCall
		var at int64
		rows.Scan(&at, &c.Session, &c.Tool, &c.Item, &c.What)
		c.At = time.Unix(at, 0)
		a.Calls = append(a.Calls, c)
	}
	return a
}

// alive says whether a process runs.
func alive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
