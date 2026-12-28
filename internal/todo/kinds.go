package todo

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// A task can be of a kind, which says what it needs next. Most are work to do and have none.
// Claude sets them: it sees and writes a kind as a tag at the end of a task's line ("#judge"). The
// database keeps them by the tasks' IDs; the list's text has no tags.
const (
	ToDo    = ""
	Reply   = "reply"   // someone waits for the user's answer
	Judge   = "judge"   // it needs the user's opinion
	Test    = "test"    // only the user can test it: nothing automatic can
	Waiting = "waiting" // for someone, a release, a date
	Later   = "later"   // an idea, or something for some day
)

// Kinds are all of them, by their names.
var Kinds = []struct{ Kind, Name string }{
	{ToDo, "To do"}, {Reply, "Reply"}, {Judge, "To judge"}, {Test, "To test"}, {Waiting, "Waiting"}, {Later, "Later"},
}

const kindsSchema = `
-- A task's kind (see kinds.go), and since when it has it.
CREATE TABLE IF NOT EXISTS kinds (
	item  TEXT PRIMARY KEY,
	kind  TEXT NOT NULL,
	since INTEGER NOT NULL  -- Unix seconds
);`

// KindName is how a kind reads: "To judge".
func KindName(kind string) string {
	for _, k := range Kinds {
		if k.Kind == kind {
			return k.Name
		}
	}
	return kind
}

// ParseKind reads a kind as a tool gives it; "todo" and "" are plain work.
func ParseKind(text string) (string, error) {
	text = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(text)), "#")
	if text == "todo" || text == "to do" {
		return ToDo, nil
	}
	for _, k := range Kinds {
		if k.Kind == text {
			return text, nil
		}
	}
	return "", fmt.Errorf("%q is not a kind: give todo, reply, judge, test, waiting or later", text)
}

type kindSince struct {
	kind  string
	since time.Time
}

func (s *store) kinds() map[string]kindSince {
	out := map[string]kindSince{}
	rows, err := s.db.Query(`SELECT item, kind, since FROM kinds`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var item, kind string
		var at int64
		rows.Scan(&item, &kind, &at)
		out[item] = kindSince{kind, time.Unix(at, 0)}
	}
	return out
}

func (s *store) setKind(item, kind string) error {
	if s.kinds()[item].kind == kind {
		return nil
	}
	var err error
	if kind == ToDo {
		_, err = s.db.Exec(`DELETE FROM kinds WHERE item = ?`, item)
	} else {
		_, err = s.db.Exec(`INSERT OR REPLACE INTO kinds (item, kind, since) VALUES (?, ?, ?)`, item, kind, time.Now().Unix())
	}
	if err == nil {
		s.logged(item, "kind: "+strings.ToLower(KindName(kind)))
	}
	return err
}

// Kinds are the tasks' kinds, by their IDs; plain work isn't there.
func (t *Compiler) Kinds() map[string]string {
	out := map[string]string{}
	if t.store != nil {
		for id, k := range t.store.kinds() {
			out[id] = k.kind
		}
	}
	return out
}

// SetKind makes a task one of a kind.
func (t *Compiler) SetKind(id, kind string) error {
	defer t.tell("SetKind", id, kind)()
	if t.store == nil {
		return errors.New("no list")
	}
	if err := t.store.setKind(id, kind); err != nil {
		return err
	}
	t.version++
	t.Changed()
	return nil
}

// --- as tags, for Claude -------------------------------------------------------------------

var tagRE = regexp.MustCompile(`\s+#(todo|reply|judge|test|waiting|later)\b`)

// tagged puts the tasks' kinds at the end of their lines, before the ID.
func tagged(text string, kinds map[string]string) string {
	if len(kinds) == 0 {
		return text
	}
	all := strings.Split(text, "\n")
	for n, l := range all {
		if m := lineRE.FindStringSubmatch(tidy(l)); m != nil && kinds[m[4]] != "" {
			all[n] = m[1] + m[2] + " " + m[3] + " #" + kinds[m[4]] + idTail(m[4])
		}
	}
	return strings.Join(all, "\n")
}

// untagged takes the kinds out of a list whose lines have IDs, by those IDs.
func untagged(text string) (string, map[string]string) {
	kinds := map[string]string{}
	all := strings.Split(text, "\n")
	for n, l := range all {
		m := lineRE.FindStringSubmatch(tidy(l))
		if m == nil {
			continue
		}
		tags := tagRE.FindAllStringSubmatch(m[3], -1)
		if len(tags) == 0 {
			continue
		}
		if k := tags[len(tags)-1][1]; k != "todo" && m[4] != "" {
			kinds[m[4]] = k
		}
		all[n] = m[1] + m[2] + " " + tagRE.ReplaceAllString(m[3], "") + idTail(m[4])
	}
	return strings.Join(all, "\n"), kinds
}

// keepKinds takes over the kinds Claude gave the tasks; a theme or a group has none.
func (t *Compiler) keepKinds(kinds map[string]string) {
	var walk func([]*Item)
	walk = func(items []*Item) {
		for _, it := range items {
			kind := kinds[it.ID]
			if it.Group() || it.Depth == 0 && len(it.Children) > 0 {
				kind = ToDo
			}
			t.store.setKind(it.ID, kind)
			walk(it.Children)
		}
	}
	walk(Parse(t.text))
}

// --- what nobody touches -------------------------------------------------------------------

const (
	tryDays   = 14 // what the user was to judge or test goes after this long untouched
	staleDays = 30 // and what is untouched this long is asked about
	staleMost = 10 // at once
)

// touched is when something last happened to each item, by its ID; byUpdates: also when the
// list's update changed its text (it never counts that it was moved).
func (s *store) touched(byUpdates bool) map[string]time.Time {
	out := map[string]time.Time{}
	rows, err := s.db.Query(`SELECT item, max(at) FROM history
		WHERE who <> 'update' OR what LIKE 'added:%' OR (? AND what LIKE 'changed:%') GROUP BY item`, byUpdates)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var item string
		var at int64
		rows.Scan(&item, &at)
		out[item] = time.UnixMilli(at)
	}
	return out
}

// untouched are the open tasks without steps that want accepts and that nothing happened to
// since a time, the ones left longest first.
func (t *Compiler) untouched(since time.Time, byUpdates bool, want func(*Item) bool) (out []*Item, in map[string]string) {
	touched, kinds, in := t.store.touched(byUpdates), t.store.kinds(), map[string]string{}
	at := func(it *Item) time.Time {
		last := touched[it.ID]
		for _, o := range []time.Time{kinds[it.ID].since, (Entry{At: t.State.Seen[KeyOf(it)]}).Time()} {
			if o.After(last) {
				last = o
			}
		}
		return last
	}
	var walk func(items []*Item, theme string)
	walk = func(items []*Item, theme string) {
		for _, it := range items {
			if len(it.Children) > 0 {
				name := theme
				if it.Depth == 0 {
					name = it.Name()
				}
				walk(it.Children, name)
			} else if last := at(it); !it.Done && it.ID != "" && last.Unix() > 0 && last.Before(since) && want(it) {
				out, in[it.ID] = append(out, it), theme
			}
		}
	}
	walk(Parse(t.Text()), "")
	slices.SortStableFunc(out, func(a, b *Item) int { return at(a).Compare(at(b)) })
	return out, in
}

// expire closes the tasks to judge or test that the user didn't, "not tried"; they can be reopened.
func (t *Compiler) expire(now time.Time) {
	if t.store == nil || t.busy {
		return
	}
	kinds := t.Kinds()
	old, themes := t.untouched(now.AddDate(0, 0, -tryDays), false, func(it *Item) bool { return kinds[it.ID] == Judge || kinds[it.ID] == Test })
	if len(old) > 0 {
		t.store.as("app", func() { t.close(old, themes, "not tried") })
	}
}

// close takes tasks from the list that were not done, and says how they went; Claude doesn't
// bring them back.
func (t *Compiler) close(items []*Item, themes map[string]string, how string) {
	text := t.Text()
	for _, it := range items {
		var ok bool
		if text, ok = removeItem(text, it.ID); !ok {
			continue
		}
		e := Entry{Text: it.Text, Theme: themes[it.ID], At: stamp(time.Now()), How: how}
		t.State.Ticked = append(t.State.Ticked, e)
		if t.State.Closed != nil {
			*t.State.Closed = append(*t.State.Closed, e)
		}
	}
	t.save()
	t.write(text)
}

// removeItem takes an item without steps out of the list, and the groups that it leaves empty.
func removeItem(text, id string) (string, bool) {
	all := lines(text)
	for n, l := range all {
		if m := lineRE.FindStringSubmatch(tidy(l)); m != nil && m[4] == id {
			rest := slices.Delete(slices.Clone(all), n, n+1)
			return strings.Join(withoutEmptyGroups(rest, text), "\n") + "\n", true
		}
	}
	return text, false
}

// Stale are open tasks that nothing happened to for a month: the user is asked whether they
// still want them, once a week at most. Not those that wait for something, or that Jira has.
func (t *Compiler) Stale(now time.Time) []*Item {
	if t.store == nil || t.paused || now.Sub((Entry{At: t.State.StaleAsked}).Time()) < 7*24*time.Hour {
		return nil
	}
	kinds, events := t.Kinds(), t.Events()
	out, _ := t.untouched(now.AddDate(0, 0, -staleDays), true, func(it *Item) bool {
		_, waits := events[it.ID]
		return !waits && kinds[it.ID] != Waiting && !Key.MatchString(it.Text)
	})
	return out[:min(staleMost, len(out))]
}

// SettleStale keeps some of the tasks that were asked about, and closes the others.
func (t *Compiler) SettleStale(asked []*Item, keep map[string]bool) {
	defer t.tell("SettleStale", asked, keep)()
	drop, themes := []*Item{}, map[string]string{}
	for _, theme := range Parse(t.Text()) {
		for _, it := range asked {
			if findItem(theme.Children, it.ID) != nil {
				themes[it.ID] = theme.Name()
			}
		}
	}
	for _, it := range asked {
		if keep[it.ID] {
			t.store.logged(it.ID, "kept: still wanted")
		} else {
			drop = append(drop, it)
		}
	}
	t.State.StaleAsked = stamp(time.Now())
	t.version++
	t.close(drop, themes, "dropped")
}
