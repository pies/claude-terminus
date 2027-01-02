package todo

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"time"
)

// A copy of a list that is kept elsewhere: by the server, here or on another computer. It shows and
// answers all that the list does, from a database in memory that Take keeps like the list's own. What
// the user does is done to the copy at once, and sent as an Action to be done to the list; what
// comes of it there then takes the place of what the copy made of it. A copy asks nobody anything:
// updates, checks and the feed are the list's.

// Action is something the user did: a method of the Compiler (one of actions), and what it was given.
type Action struct {
	Do   string            `json:"do"`
	Args []json.RawMessage `json:"args,omitempty"`
}

// Parts are what a copy has of its list, each as JSON: "state", "about", and the tables of the
// database, "t:items" and so on.
type Parts map[string]json.RawMessage

// copied are the tables a copy has, with what it needs of each. Not the history (History is asked
// for) and what was archived.
var copied = map[string]string{"items": "", "sessions": "", "events": "", "origins": "", "priorities": "", "kinds": "", "notnow": "",
	"feed": "", "feed_topics": "", "feed_state": "", "feed_stats": "", "mcp_servers": "", "mcp_calls": "WHERE at >= unixepoch('now', '-1 day')"}

// about is what a list is besides its state and its tables.
type about struct {
	Project, Folder, Source, Target         string
	NotMine                                 []string
	Issues                                  []Issue
	Error                                   string
	Busy, Paused, CanUndo, Feeding, Serving bool
}

// View is how the user has the list shown.
type View struct {
	Collapsed []string `json:"collapsed"`
	HideDone  bool     `json:"hide_done"`
	ShowNav   bool     `json:"show_nav"`
	Sort      string   `json:"sort"`
}

// actions are what a copy can ask for. (Not by reflection from their names: the program would then
// have to keep every method of every type.)
var actions = map[string]any{
	"Toggle": (*Compiler).Toggle, "Reopen": (*Compiler).Reopen, "Add": (*Compiler).Add, "Settle": (*Compiler).Settle,
	"Undo": (*Compiler).Undo, "Refresh": (*Compiler).Refresh, "SetView": (*Compiler).SetView,
	"SetNotNow": (*Compiler).SetNotNow, "SetKind": (*Compiler).SetKind, "SetPriority": (*Compiler).SetPriority,
	"SettleStale": (*Compiler).SettleStale, "SetEvent": (*Compiler).SetEvent, "EditItem": (*Compiler).EditItem,
	"AddUnder": (*Compiler).AddUnder, "LinkSession": (*Compiler).LinkSession,
	"RunCheck": (*Compiler).RunCheck, "AllowCheck": (*Compiler).AllowCheck, "DropCheck": (*Compiler).DropCheck,
	"SeeFeed": (*Compiler).SeeFeed, "LookAtFeed": (*Compiler).LookAtFeed, "LookAtServers": (*Compiler).LookAtServers,
	"SetFeedOptions": (*Compiler).SetFeedOptions, "AddFeed": (*Compiler).AddFeed, "AddFeedAll": (*Compiler).AddFeedAll,
	"StarFeed":    func(t *Compiler, on bool, keys []string) { t.StarFeed(on, keys...) },
	"DismissFeed": func(t *Compiler, keys []string) { t.DismissFeed(keys...) },
	"Tick":        (*Compiler).Tick, "Reword": (*Compiler).Reword, "TaskOfFeed": (*Compiler).TaskOfFeed, // from a page
	"Answer": (*Compiler).Answer, "MoveTask": (*Compiler).MoveTask, "Wait": (*Compiler).Wait,
}

// NewCopy is an empty copy, which Take fills. send takes what the user does, in order.
func NewCopy(send func(Action)) (*Compiler, error) {
	t := &Compiler{Config: &Config{}, send: send}
	var err error
	if t.store, err = openStore(":memory:"); err != nil {
		return nil, err
	}
	t.store.who, t.store.far = "you", true
	t.After, t.Changed = func(time.Duration, func()) {}, func() {}
	t.State.Offsets = map[string]int64{}
	return t, nil
}

// IsCopy: the list is kept elsewhere.
func (t *Compiler) IsCopy() bool { return t.send != nil }

// tell sends what the user does to a copy, unless it is a part of something that was sent. The
// returned function is called when that is done to the copy too.
func (t *Compiler) tell(do string, args ...any) (done func()) {
	if t.send == nil {
		return func() {}
	}
	if t.telling++; t.telling == 1 {
		a := Action{Do: do}
		for _, x := range args {
			data, err := json.Marshal(x)
			if err != nil { // they are all plain data
				panic(err)
			}
			a.Args = append(a.Args, data)
		}
		t.changedHere = true
		t.send(a)
	}
	return func() { t.telling-- }
}

// Do does what the user did to a copy.
func (t *Compiler) Do(a Action) error {
	f, ok := actions[a.Do]
	if !ok {
		return fmt.Errorf("Unknown to the list: %q", a.Do)
	}
	v := reflect.ValueOf(f)
	in := []reflect.Value{reflect.ValueOf(t)}
	if len(a.Args) != v.Type().NumIn()-1 {
		return fmt.Errorf("%s of the list needs other arguments", a.Do)
	}
	for i, data := range a.Args {
		p := reflect.New(v.Type().In(i + 1))
		if err := json.Unmarshal(data, p.Interface()); err != nil {
			return fmt.Errorf("%s of the list: %w", a.Do, err)
		}
		if p.Elem().Kind() == reflect.Pointer && p.Elem().IsNil() {
			return fmt.Errorf("%s of the list needs an item", a.Do)
		}
		in = append(in, p.Elem())
	}
	if out := v.Call(in); len(out) > 0 {
		if err, ok := out[len(out)-1].Interface().(error); ok {
			return err
		}
	}
	return nil
}

// Parts are what a copy of the list has to have now.
func (t *Compiler) Parts() (Parts, error) {
	if t.store == nil {
		return nil, errors.New(cmp.Or(t.Error, "the list has no database"))
	}
	t.Text()
	t.store.activity(time.Now()) // forgets the MCP servers that are gone
	out := Parts{}
	put := func(name string, v any) error {
		data, err := json.Marshal(v)
		out[name] = data
		return err
	}
	s := t.State // without what only the updates need
	s.Offsets, s.Notes, s.Answers, s.Ticked, s.Added, s.Jira, s.SeenText, s.Resolving = nil, nil, nil, nil, nil, nil, nil, nil
	if err := put("state", s); err != nil {
		return nil, err
	}
	if err := put("about", about{t.Project, t.Folder, t.Source, t.Target, t.NotMine, t.Issues, t.Error, t.Busy(), t.paused, t.CanUndo(), t.feeding, t.serving}); err != nil {
		return nil, err
	}
	for name, where := range copied {
		tab, err := t.store.table(name, where)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if err := put("t:"+name, tab); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Take makes the copy like its list again. all is what came of the list so far, new what of that
// came just now.
func (t *Compiler) Take(all, new Parts) {
	if t.changedHere { // what the user did here gives way to what came of it there
		new, t.changedHere = all, false
	}
	for name, data := range new {
		if err := t.takePart(name, data); err != nil {
			slog.Warn("a part of the list was not taken over", "part", name, "error", err)
		}
	}
	if text, err := t.store.load(); err == nil {
		t.text = text
	}
	t.feed = nil
	t.version++
	t.feedVersion++
	t.Changed()
}

func (t *Compiler) takePart(name string, data json.RawMessage) error {
	switch table, ok := strings.CutPrefix(name, "t:"); {
	case ok:
		if _, ok := copied[table]; !ok {
			return nil // a newer server's
		}
		var tab tableData
		d := json.NewDecoder(bytes.NewReader(data))
		d.UseNumber()
		if err := d.Decode(&tab); err != nil {
			return err
		}
		return t.store.setTable(table, tab)
	case name == "state":
		var s State
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		s.Offsets = map[string]int64{}
		t.State = s
	case name == "about":
		var a about
		if err := json.Unmarshal(data, &a); err != nil {
			return err
		}
		t.Project, t.Folder, t.Source, t.Target, t.NotMine = a.Project, a.Folder, a.Source, a.Target, a.NotMine
		t.Issues, t.Error, t.busy, t.forced, t.paused, t.canUndo, t.feeding, t.serving = a.Issues, a.Error, a.Busy, false, a.Paused, a.CanUndo, a.Feeding, a.Serving
	}
	return nil
}

// Retire ends the use of a list here: another one has it now.
func (t *Compiler) Retire() {
	t.retired = true
	if t.store != nil && !t.busy && !t.feeding && !t.serving && !t.titling && !t.looking && !t.linking && !t.reading { // else what runs still finds it
		t.store.close()
		t.store = nil
	}
}

// --- the tables ---------------------------------------------------------------------------

type tableData struct {
	Cols []string `json:"cols"`
	Rows [][]any  `json:"rows"`
}

func (s *store) table(name, where string) (out tableData, err error) {
	rows, err := s.db.Query("SELECT * FROM " + name + " " + where + " ORDER BY rowid")
	if err != nil {
		return out, err
	}
	defer rows.Close()
	if out.Cols, err = rows.Columns(); err != nil {
		return out, err
	}
	for rows.Next() {
		row, to := make([]any, len(out.Cols)), make([]any, len(out.Cols))
		for i := range row {
			to[i] = &row[i]
		}
		if err := rows.Scan(to...); err != nil {
			return out, err
		}
		for i, v := range row {
			if b, ok := v.([]byte); ok {
				row[i] = string(b)
			}
		}
		out.Rows = append(out.Rows, row)
	}
	return out, rows.Err()
}

// setTable replaces what a table has. Columns that this version doesn't know are left out.
func (s *store) setTable(name string, tab tableData) error {
	have, err := s.table(name, "WHERE 0")
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for _, c := range have.Cols {
		known[c] = true
	}
	var cols, marks []string
	var at []int
	for i, c := range tab.Cols {
		if known[c] {
			cols, marks, at = append(cols, c), append(marks, "?"), append(at, i)
		}
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("DELETE FROM " + name); err != nil {
		return err
	}
	if len(cols) > 0 {
		ins, err := tx.Prepare("INSERT INTO " + name + " (" + strings.Join(cols, ", ") + ") VALUES (" + strings.Join(marks, ", ") + ")")
		if err != nil {
			return err
		}
		defer ins.Close()
		for _, row := range tab.Rows {
			if len(row) != len(tab.Cols) {
				return errors.New("a row has not all columns")
			}
			var vals []any
			for _, i := range at {
				v := row[i]
				if n, ok := v.(json.Number); ok {
					v = n.String() // the column makes it a number again
				}
				vals = append(vals, v)
			}
			if _, err := ins.Exec(vals...); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// --- checks -------------------------------------------------------------------------------

// RunCheck has a session look into a question. Which it is goes by its ID: what the session is told,
// and may do, is the list's to say.
func (t *Compiler) RunCheck(q Question) {
	defer t.tell("RunCheck", q)()
	if t.IsCopy() || t.Run == nil {
		return
	}
	if own, ok := t.ownQuestion(q.ID); ok {
		t.Run(own)
	}
}

func (t *Compiler) ownQuestion(id string) (Question, bool) {
	if id == "" {
		return Question{}, false
	}
	items := Parse(t.Text())
	if key, ok := strings.CutPrefix(id, resolveID); ok {
		if it := findKey(items, key); it != nil {
			return t.ResolveNow(it, time.Now()), true
		}
		return Question{}, false
	}
	if item, ok := strings.CutPrefix(id, eventID); ok {
		e, waits := t.Events()[item]
		if it := findItem(items, item); it != nil && waits {
			return t.EventCheck(it, e), true
		}
		return Question{}, false
	}
	for _, q := range t.State.Questions {
		if q.ID == id && q.Kind == "run" {
			return q, true
		}
	}
	for _, c := range t.State.Checks { // once more
		if c.ID == id {
			return c.Question, true
		}
	}
	return Question{}, false
}

func findKey(items []*Item, key string) *Item {
	for _, it := range items {
		if KeyOf(it) == key {
			return it
		}
		if f := findKey(it.Children, key); f != nil {
			return f
		}
	}
	return nil
}

// AllowCheck gives a check's session the permission it waits for.
func (t *Compiler) AllowCheck(session string) {
	defer t.tell("AllowCheck", session)()
	if t.Allow != nil {
		t.Allow(session)
	}
}

// SetView keeps how the list is shown.
func (t *Compiler) SetView(v View) {
	t.State.Collapsed, t.State.HideDone, t.State.ShowNav, t.State.Sort = v.Collapsed, v.HideDone, v.ShowNav, v.Sort
	t.SaveView()
}

// StampNew notes when the items that are new in the list came. The first time, their times are read
// from the list's history, which takes a while. changed: there is something to save.
func (t *Compiler) StampNew() (changed bool) {
	if t.IsCopy() || t.store == nil {
		return false
	}
	items := Parse(t.Text())
	changed = t.State.Stamp(items, time.Now())
	if t.State.SeenDated || t.dating {
		return changed
	}
	t.dating = true
	go func() {
		found := t.SeenFromHistory(items)
		t.Post(func() {
			t.dating = false
			for key, at := range found {
				if now, ok := t.State.Seen[key]; ok && at < now {
					t.State.Seen[key] = at
				}
			}
			t.State.SeenDated = true
			t.version++
			t.SaveView()
		})
	}()
	return changed
}
