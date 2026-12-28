package todo

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// A task can wait for an event: a time, or something that a check finds out, like an app's
// version on production. A time is the app's to watch; the other is looked into by a hidden
// session, like the check whether a task is done, every half hour or when asked. When it
// happens the user is told, and the task shows it on top of its theme until they act on it.

const (
	eventID    = "event:" // what an event check's ID starts with
	eventAgain = 30 * time.Minute
)

// Event is what a task waits for.
type Event struct {
	Item                     string
	At                       time.Time // a time; zero: none
	What                     string    // something to check; "": none
	Since, Checked, Happened time.Time
	Note                     string // what the last check found
	After                    string // the ID of a task that has to be done first; "": none
	AfterText                string // that task's text; "" when it is no longer on the list
	AfterDone                bool   // that task is done, or no longer on the list
	Email                    string // an email a reply to which it waits for (its subject, who it went to, when, or its link); "": none
}

// ToCheck: a session has to look into it (something elsewhere, or a reply to an email).
func (e Event) ToCheck() bool { return e.What != "" || e.Email != "" }

// ready: its time came, and the task it waits for is done.
func (e Event) ready(now time.Time) bool {
	return !now.Before(e.At) && (e.After == "" || e.AfterDone)
}

// Waiting: it has not happened yet.
func (e Event) Waiting() bool { return e.Happened.IsZero() }

// Label is what the task shows of it.
func (e Event) Label() string {
	when := ""
	if !e.At.IsZero() {
		when = e.At.Format("Mon 2 Jan 15:04")
		if e.At.Hour() == 0 && e.At.Minute() == 0 {
			when = e.At.Format("Mon 2 Jan")
		}
	}
	var label string
	if e.Email != "" {
		reply := "a reply to “" + e.Email + "”"
		if e.What != "" {
			reply = e.What + ", and " + reply
		}
		e.What = reply
	}
	switch {
	case e.What != "" && when != "":
		label = e.What + " (from " + when + ")"
	case e.What != "":
		label = e.What
	default:
		label = when
	}
	if e.After != "" {
		after := "another task"
		if e.AfterText != "" {
			after, _ = Split(e.AfterText)
			after = strings.TrimSpace(Key.ReplaceAllString(MR.ReplaceAllString(after, ""), ""))
		}
		after = "after “" + after + "”"
		if label == "" {
			return after
		}
		return label + ", " + after
	}
	return label
}

var eventPrompt = `A task on my to-do list waits for something to happen: %q.
The task: %q.
Find out whether it has happened, as far as read-only means allow: use the tools you have for it (a changelog or deployment tool, GitLab pipelines and tags, Argo CD or Kubernetes, Jira, logs). Don't change anything.
Start the Result line with "Happened." when it has, else with "Not yet.", then what you found in at most 10 words (when it happened, or where it stands).`

func (s *store) setEvent(e Event) error {
	_, err := s.db.Exec(`INSERT OR REPLACE INTO events (item, at, what, since, checked, happened, note, after, email) VALUES (?, ?, ?, ?, 0, 0, '', ?, ?)`,
		e.Item, unix(e.At), e.What, time.Now().Unix(), e.After, e.Email)
	if err == nil {
		s.logged(e.Item, "waits for "+s.events()[e.Item].Label())
	}
	return err
}

func (s *store) clearEvent(item string) {
	if r, _ := s.db.Exec(`DELETE FROM events WHERE item = ?`, item); r != nil {
		if n, _ := r.RowsAffected(); n > 0 {
			s.logged(item, "waits for nothing")
		}
	}
}

func (s *store) eventChecked(item, note string, happened bool) {
	now := time.Now().Unix()
	if happened {
		s.db.Exec(`UPDATE events SET checked = ?, happened = ?, note = ? WHERE item = ?`, now, now, note, item)
		s.logged(item, strings.TrimSuffix("what it waited for happened: "+note, ": "))
	} else {
		s.db.Exec(`UPDATE events SET checked = ?, note = ? WHERE item = ?`, now, note, item)
	}
}

func (s *store) events() map[string]Event {
	out := map[string]Event{}
	rows, err := s.db.Query(`SELECT e.item, e.at, e.what, e.since, e.checked, e.happened, e.note, e.after, COALESCE(i.text, ''), COALESCE(i.done, 1), e.email
		FROM events e LEFT JOIN items i ON i.id = e.after AND e.after != ''`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var e Event
		var at, since, checked, happened int64
		rows.Scan(&e.Item, &at, &e.What, &since, &checked, &happened, &e.Note, &e.After, &e.AfterText, &e.AfterDone, &e.Email)
		e.At, e.Since, e.Checked, e.Happened = fromUnix(at), fromUnix(since), fromUnix(checked), fromUnix(happened)
		out[e.Item] = e
	}
	return out
}

func unix(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

func fromUnix(n int64) time.Time {
	if n == 0 {
		return time.Time{}
	}
	return time.Unix(n, 0)
}

// ParseWhen reads a time the user or Claude gives: "2026-12-16 09:00", "2026-12-16", "16.12
// 9:00", "09:00" (today, else tomorrow), in local time.
func ParseWhen(text string, now time.Time) (time.Time, error) {
	text = strings.TrimSpace(text)
	for _, f := range []string{time.RFC3339, "2006-01-02 15:04", "2006-01-02T15:04", "2006-01-02", "2.1.2006 15:04", "2.1.2006", "2.1 15:04", "2.1"} {
		if t, err := time.ParseInLocation(f, text, now.Location()); err == nil {
			if t.Year() == 0 { // no year: the next such day
				t = t.AddDate(now.Year(), 0, 0)
				if t.Before(now.Add(-12 * time.Hour)) {
					t = t.AddDate(1, 0, 0)
				}
			}
			return t, nil
		}
	}
	if t, err := time.ParseInLocation("15:04", text, now.Location()); err == nil {
		t = time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), 0, 0, now.Location())
		if t.Before(now) {
			t = t.AddDate(0, 0, 1)
		}
		return t, nil
	}
	return time.Time{}, fmt.Errorf("%q is not a time: give it as 2026-12-16 09:00", text)
}

// Events are what the list's tasks wait for, by the tasks' IDs.
func (t *Compiler) Events() map[string]Event {
	if t.store == nil {
		return nil
	}
	return t.store.events()
}

// SetEvent makes a task wait for a time, or for something a check finds out, or both (what is
// checked from that time on). Neither: it waits for nothing.
func (t *Compiler) SetEvent(id string, at time.Time, what, after, email string) error {
	defer t.tell("SetEvent", id, at, what, after, email)()
	if t.store == nil {
		return errors.New("no list")
	}
	what, email = strings.Join(strings.Fields(what), " "), strings.Join(strings.Fields(email), " ")
	if at.IsZero() && what == "" && after == "" && email == "" {
		t.store.clearEvent(id)
	} else if err := t.store.setEvent(Event{Item: id, At: at, What: what, After: after, Email: email}); err != nil {
		return err
	}
	t.version++ // the list sees the change at once
	t.Changed()
	return nil
}

// ClearEvent: the task waits for nothing (or the user saw that it happened).
func (t *Compiler) ClearEvent(id string) { t.SetEvent(id, time.Time{}, "", "", "") }

// DueEvents marks the events whose time has come and that have nothing to check as happened,
// and gives them, for the user to be told.
func (t *Compiler) DueEvents(now time.Time) (due []Event) {
	if t.store == nil {
		return nil
	}
	for _, e := range t.store.events() {
		if e.Waiting() && !e.ToCheck() && (!e.At.IsZero() || e.After != "") && e.ready(now) {
			t.store.as("app", func() { t.store.eventChecked(e.Item, "", true) })
			due = append(due, e)
		}
	}
	if len(due) > 0 { // this connection's own writes don't change data_version
		t.version++
		t.Changed()
	}
	return due
}

// NextEventCheck is the next event that a session should check, as a question for it; false if
// there is none now. One at a time, each at most every half hour, and a time first has to come.
func (t *Compiler) NextEventCheck(now time.Time) (Question, bool) {
	if t.store == nil || t.paused || t.Other != nil && t.Other() {
		return Question{}, false
	}
	for _, c := range t.State.Checks {
		if strings.HasPrefix(c.ID, eventID) && !c.Over() {
			return Question{}, false
		}
	}
	items := Parse(t.Text())
	var next *Event
	foreign := t.store.foreign()
	for _, e := range t.store.events() {
		if foreign[e.Item] != "" {
			continue
		}
		if !e.Waiting() || !e.ToCheck() || !e.ready(now) || now.Sub(cmp.Or(e.Checked, e.Since)) < eventAgain && !e.Checked.IsZero() {
			continue
		}
		if it := findItem(items, e.Item); it == nil || it.Done {
			continue
		}
		if next == nil || e.Checked.Before(next.Checked) {
			e := e
			next = &e
		}
	}
	if next == nil {
		return Question{}, false
	}
	return t.EventCheck(findItem(items, next.Item), *next), true
}

// EventCheck is the question for a session that checks whether a task's event happened.
func (t *Compiler) EventCheck(it *Item, e Event) Question {
	title, _ := Split(it.Text)
	prompt := fmt.Sprintf(eventPrompt, e.What, it.Text)
	var allow []string
	if e.Email != "" {
		allow = MailReadTools
		prompt = fmt.Sprintf(replyPrompt, e.Email, e.Since.Format("2006-01-02 15:04"), it.Text)
		if e.What != "" {
			prompt += fmt.Sprintf("\nIt also waits for this, which counts only together with the reply: %q.", e.What)
		}
	}
	return Question{ID: eventID + it.ID, Kind: "run", About: title, Label: "Check the Event",
		Text:   "Has it happened: " + e.Label() + "?",
		Prompt: prompt, Allow: allow}
}

// MailReadTools: the claude.ai Gmail connector's read-only tools, which an email
// check may use without asking. Sending, replying and drafts still ask.
var MailReadTools = []string{"mcp__claude_ai_Gmail__search_threads", "mcp__claude_ai_Gmail__get_thread", "mcp__claude_ai_Gmail__get_message"}

var replyPrompt = `A task on my to-do list waits for a reply to an email: %q (it waits since %s).
The task: %q.
Look in my email with the tools you have for it (the claude.ai Gmail connector's search_threads, get_thread and get_message, or another mail connector or command): find that email and whether anyone replied to it after it was sent. Only read: don't send, reply, draft, label, archive or delete anything.
Start the Result line with "Happened." when there is a reply, else with "Not yet.", then what you found in at most 10 words (who replied and when, or that there is none). When you have no way to read my email, start it with "Not yet." and say "no email access".`

// CheckingEvent: a session checks now whether the task's event happened.
func (t *Compiler) CheckingEvent(it *Item) bool {
	for _, c := range t.State.Checks {
		if c.ID == eventID+it.ID && !c.Over() {
			return true
		}
	}
	return false
}

// IsEvent: a check of whether a task's event happened.
func (c *Check) IsEvent() bool { return strings.HasPrefix(c.ID, eventID) }

var notYetRE = regexp.MustCompile(`(?i)^[\s*_]*(not yet|happened)[\s*_]*[.:,-]?[\s*_]*`)

// eventResult keeps what a check of an event found. It gives the event if it happened.
func (t *Compiler) eventResult(c *Check) (Event, bool) {
	id, ok := strings.CutPrefix(c.ID, eventID)
	if !ok || t.store == nil {
		return Event{}, false
	}
	happened := strings.HasPrefix(strings.ToLower(strings.TrimLeft(c.Result, " *_")), "happened")
	note := strings.TrimSpace(notYetRE.ReplaceAllString(c.Result, ""))
	t.store.as("check", func() { t.store.eventChecked(id, cmp.Or(note, c.Result), happened) })
	t.version++
	e, ok := t.store.events()[id]
	return e, ok && happened
}
