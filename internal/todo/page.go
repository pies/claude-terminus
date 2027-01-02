package todo

import (
	"errors"
	"slices"
	"strings"
	"time"
)

// Page is the list and its feed ready to be shown, for a client that is not made of this code: the
// phone app. What it doesn't know it says by the tasks' IDs (Tick and the like).
type Page struct {
	Open  int                 `json:"open"`
	Error string              `json:"error,omitempty"`
	Areas []PagePart          `json:"areas"` // the themes and their groups, in the list's order
	Next  []PagePart          `json:"next"`  // the same tasks by what's next
	Tasks map[string]PageTask `json:"tasks"`
	Feed  PageFeed            `json:"feed"`

	Asks   []PageAsk   `json:"asks,omitempty"`   // what Claude needs from the user
	Checks []PageCheck `json:"checks,omitempty"` // what sessions look into, or found
	Closed []Entry     `json:"closed,omitempty"` // in the last days
	Places []string    `json:"places,omitempty"` // where a task can be moved to: Place
}

// PageAsk is a Question.
type PageAsk struct {
	ID      string   `json:"id"`
	Kind    string   `json:"kind"` // question or run
	About   string   `json:"about,omitempty"`
	Text    string   `json:"text"`
	Options []string `json:"options,omitempty"`
	Label   string   `json:"label,omitempty"`
	Told    string   `json:"told,omitempty"` // what the session of a run is told
}

type PageCheck struct {
	ID      string `json:"id"`
	Session string `json:"session"`
	About   string `json:"about,omitempty"`
	Text    string `json:"text"`
	State   string `json:"state"` // as Check.State
	Result  string `json:"result,omitempty"`
	Asks    bool   `json:"asks,omitempty"`
}

// PageWait is what a task waits for, as it is edited.
type PageWait struct {
	When  string `json:"when,omitempty"`
	What  string `json:"what,omitempty"`
	After string `json:"after,omitempty"` // a task's ID
	Email string `json:"email,omitempty"`
}

// PagePart is a heading with tasks, by their IDs.
type PagePart struct {
	Key   string   `json:"key"`
	Name  string   `json:"name"`
	Note  string   `json:"note,omitempty"`
	Depth int      `json:"depth,omitempty"` // of a group in a theme: 1, and more in another group
	Tasks []string `json:"tasks,omitempty"`
}

type PageTask struct {
	Text     string     `json:"text"` // all of it, to be edited
	Title    string     `json:"title"`
	Details  string     `json:"details,omitempty"`
	Place    string     `json:"place,omitempty"`
	Priority int        `json:"priority,omitempty"`
	Kind     string     `json:"kind,omitempty"`
	From     string     `json:"from,omitempty"`
	FromLink string     `json:"fromLink,omitempty"`
	Links    []Link     `json:"links,omitempty"`
	Waits    string     `json:"waits,omitempty"` // for what
	Wait     *PageWait  `json:"wait,omitempty"`
	Ready    bool       `json:"ready,omitempty"` // that happened
	Note     string     `json:"note,omitempty"`  // what a check of that found
	NotDone  string     `json:"notDone,omitempty"`
	Checking bool       `json:"checking,omitempty"`
	Back     bool       `json:"back,omitempty"` // put back with Not Now
	Session  string     `json:"session,omitempty"`
	Steps    []PageStep `json:"steps,omitempty"`
}

type PageStep struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Done  bool   `json:"done,omitempty"`
	Depth int    `json:"depth,omitempty"`
}

type PageFeed struct {
	At      time.Time   `json:"at,omitzero"` // when it last looked
	Looking bool        `json:"looking,omitempty"`
	Failed  string      `json:"failed,omitempty"` // "none": there is no source to read; "off": all are turned off
	Unseen  int         `json:"unseen,omitempty"`
	Loose   []PageItem  `json:"loose,omitempty"` // not sorted yet
	Topics  []PageTopic `json:"topics,omitempty"`
}

type PageTopic struct {
	Name    string      `json:"name"`
	Summary string      `json:"summary,omitempty"`
	Needs   bool        `json:"needs,omitempty"`
	Parts   []PageLines `json:"parts"`
}

// PageLines are things that say the same, or one on its own.
type PageLines struct {
	Title string     `json:"title,omitempty"`
	Items []PageItem `json:"items"`
}

type PageItem struct {
	FeedItem
	New bool `json:"new,omitempty"`
}

// Page shows the open tasks, and the feed.
func (t *Compiler) Page(now time.Time) *Page {
	items := Parse(t.Text())
	p := &Page{Open: OpenCount(items), Error: t.Error, Areas: []PagePart{}, Next: []PagePart{}, Tasks: map[string]PageTask{}}
	events, prio, kinds, origins, back := t.Events(), t.Priorities(), t.Kinds(), t.Origins(), t.NotNow(now)

	loose := PagePart{Key: "loose"}
	var walk func(items []*Item, place string, in *PagePart, depth int)
	walk = func(items []*Item, place string, in *PagePart, depth int) {
		var ready, rest []string
		for _, it := range items {
			if HoldsTasks(it) || it.Done || it.ID == "" {
				continue
			}
			task := t.pageTask(it, place)
			e, waits := events[it.ID]
			if waits {
				task.Waits, task.Ready, task.Note = e.Label(), !e.Waiting(), e.Note
				task.Wait = &PageWait{What: e.What, After: e.After, Email: e.Email}
				if !e.At.IsZero() {
					task.Wait.When = e.At.Format("2006-01-02 15:04")
				}
			}
			task.Priority, task.Kind, task.Back = prio[it.ID], kinds[it.ID], back[it.ID]
			task.From, task.FromLink = origins[it.ID].Label(), origins[it.ID].Link
			p.Tasks[it.ID] = task
			if task.Ready { // on top, as in the desktop app
				ready = append(ready, it.ID)
			} else {
				rest = append(rest, it.ID)
			}
		}
		in.Tasks = append(ready, rest...)
		if depth > 0 {
			p.Areas = append(p.Areas, *in)
		}
		for _, it := range items {
			if HoldsTasks(it) && it.OpenTasks() > 0 {
				name := it.Name()
				if place != "" {
					name = place + ": " + name
				}
				walk(it.Children, name, &PagePart{Key: KeyOf(it), Name: Capital(it.Name()), Depth: depth}, depth+1)
			}
		}
	}
	walk(items, "", &loose, 0)
	if len(loose.Tasks) > 0 {
		p.Areas = slices.Insert(p.Areas, 0, loose)
	}
	for _, s := range NextSections(OpenOnly(items), kinds, prio, back, func(id string) (bool, bool) {
		e, ok := events[id]
		return ok && e.Waiting(), ok && !e.Waiting()
	}) {
		part := PagePart{Key: s.Key, Name: s.Name}
		for _, x := range s.Tasks {
			if _, ok := p.Tasks[x.It.ID]; ok {
				part.Tasks = append(part.Tasks, x.It.ID)
			}
		}
		if len(part.Tasks) > 0 {
			p.Next = append(p.Next, part)
		}
	}
	p.Feed = t.pageFeed()
	for _, q := range t.State.Questions {
		if t.Paused() {
			break
		}
		a := PageAsk{ID: q.ID, Kind: q.Kind, About: q.About, Text: q.Text, Options: q.Options, Label: q.Label}
		if q.Kind == "run" {
			a.Told = q.Told()
		}
		p.Asks = append(p.Asks, a)
	}
	for _, c := range t.State.Checks {
		if !c.Hidden() {
			p.Checks = append(p.Checks, PageCheck{c.ID, c.Session, c.About, c.Text, c.State, c.Result, c.Asks})
		}
	}
	p.Closed, p.Places = t.Closed(), Places(t.Text(), "")
	return p
}

func (t *Compiler) pageTask(it *Item, place string) PageTask {
	title, details := Split(it.Text)
	k := PageTask{Text: it.Text, Title: Capital(Bare(title)), Details: Capital(Bare(details)), Place: place, Links: t.Links(it.Text), Checking: t.Checking(it), Session: t.SessionOf(it.ID)}
	k.NotDone, _ = t.NotDoneWhy(it)
	var steps func(items []*Item, depth int)
	steps = func(items []*Item, depth int) {
		for _, c := range items {
			title, details := Split(c.Text)
			if details = Bare(details); details != "" {
				title += " · " + details
			}
			k.Steps = append(k.Steps, PageStep{c.ID, Capital(Bare(title)), c.Done, depth})
			steps(c.Children, depth+1)
		}
	}
	steps(it.Children, 0)
	return k
}

func (t *Compiler) pageFeed() (f PageFeed) {
	f.At, f.Looking, f.Failed, _ = t.FeedStatus()
	switch f.Failed {
	case FeedNoSources:
		f.Failed = "none"
	case FeedAllOff:
		f.Failed = "off"
	}
	seen := t.FeedSeen()
	item := func(it FeedItem) PageItem { return PageItem{it, it.Got.After(seen)} }
	all := t.Feed()
	for _, it := range all {
		if it.Got.After(seen) {
			f.Unseen++
		}
	}
	cards, loose := FeedCards(all, t.FeedTopics())
	for _, it := range loose {
		f.Loose = append(f.Loose, item(it))
	}
	for _, c := range cards {
		tp := PageTopic{Name: c.Name, Summary: c.Summary, Needs: c.Needs}
		for _, part := range c.Parts {
			l := PageLines{Title: part.Title}
			for _, it := range part.Items {
				l.Items = append(l.Items, item(it))
			}
			tp.Parts = append(tp.Parts, l)
		}
		f.Topics = append(f.Topics, tp)
	}
	return f
}

// --- what a page's user does ----------------------------------------------------------------

var errGone = errors.New("The task is no longer on the list")

// placeOf is the item with the ID, and what it is under, as the desktop app has it.
func placeOf(items []*Item, id, place string) (*Item, string) {
	for _, it := range items {
		if it.ID == id {
			return it, place
		}
		name := it.Text
		if HoldsTasks(it) {
			name = it.Name()
		}
		if place != "" {
			name = place + ": " + name
		}
		if f, at := placeOf(it.Children, id, name); f != nil {
			return f, at
		}
	}
	return nil, ""
}

// Tick makes a task or a step done, or open again. It is no error if it is that already.
func (t *Compiler) Tick(id string, done bool) error {
	it, place := placeOf(Parse(t.Text()), id, "")
	if it == nil || id == "" {
		return errGone
	}
	if it.Done != done {
		t.Toggle(it, place)
	}
	return nil
}

// Reword gives a task another text.
func (t *Compiler) Reword(id, text string) error {
	if it, _ := placeOf(Parse(t.Text()), id, ""); it == nil || id == "" {
		return errGone
	}
	return t.EditItem(id, text, "", "", t.Origins()[id])
}

// Answer settles the question with this ID: how is "answered", with what was said, or "dismissed".
func (t *Compiler) Answer(id, how, said string) error {
	i := slices.IndexFunc(t.State.Questions, func(q Question) bool { return q.ID == id })
	if i < 0 {
		return errors.New("That question is no longer there")
	}
	t.Settle(t.State.Questions[i], how, said)
	return nil
}

// MoveTask puts a task in another theme or group; "": on its own, on top.
func (t *Compiler) MoveTask(id, place string) error {
	it, _ := placeOf(Parse(t.Text()), id, "")
	if it == nil || id == "" {
		return errGone
	}
	list, ok := moveTo(t.Text(), id, place)
	if !ok {
		return errors.New("The list has no “" + place + "” any more")
	}
	if err := t.keep(list); err != nil {
		return err
	}
	t.version++
	t.Changed()
	return nil
}

// Wait says what a task waits for, with the time as the user typed it; nothing of it: for nothing.
func (t *Compiler) Wait(id string, w PageWait) error {
	if it, _ := placeOf(Parse(t.Text()), id, ""); it == nil || id == "" {
		return errGone
	}
	var at time.Time
	if strings.TrimSpace(w.When) != "" {
		var err error
		if at, err = ParseWhen(w.When, time.Now()); err != nil {
			return err
		}
	}
	return t.SetEvent(id, at, w.What, w.After, w.Email)
}

// TaskOfFeed makes one task of the feed's things with these keys.
func (t *Compiler) TaskOfFeed(title, detail string, keys []string) error {
	var items []FeedItem
	for _, it := range t.Feed() {
		if slices.Contains(keys, it.Key) {
			items = append(items, it)
		}
	}
	if len(items) == 0 {
		return errors.New("That is no longer there")
	}
	t.AddFeedAll(title, detail, items)
	return nil
}

// Work is what a session for a task starts with (WorkText with details, the user's own words), and
// the session that works on it already.
func (t *Compiler) Work(id, details string) (text, session string, err error) {
	it, place := placeOf(Parse(t.Text()), id, "")
	if it == nil || id == "" {
		return "", "", errGone
	}
	if text = t.WorkText(it, place); details != "" {
		text = t.Brief(it, place) + "\n\n" + details
	}
	return text, t.SessionOf(id), nil
}
