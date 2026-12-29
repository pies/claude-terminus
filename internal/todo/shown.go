package todo

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// How the list is shown, wherever that is: the desktop app has it from its copy (copy.go), a phone
// gets it ready-made (page.go).

// NextSection is a part of the list by what's next.
type NextSection struct {
	Key, Name string
	Tasks     []NextTask
}

// NextTask is a task (with its steps), and the theme and groups it is in.
type NextTask struct {
	It    *Item
	Place string
}

// NextSections sorts the open tasks into sections: what is urgent or someone waits for, then
// work, what to judge and test, what waits, what the user put back, and what is for later. Within
// one, the order stays, by priority.
const NotNowSection = "notnow" // the tasks put back

func NextSections(items []*Item, kinds map[string]string, prio map[string]int, back map[string]bool, waits func(id string) (waiting, ready bool)) []NextSection {
	out := []NextSection{{Key: "first", Name: "First"}, {Key: "todo", Name: "To do"}, {Key: Judge, Name: "To judge"}, {Key: Test, Name: "To test"},
		{Key: Waiting, Name: "Waiting"}, {Key: NotNowSection, Name: "Not now"}, {Key: Later, Name: "Later"}}
	section := func(it *Item) int {
		waiting, ready := waits(it.ID)
		p := prio[it.ID]
		switch kind := kinds[it.ID]; {
		case kind == Later && !ready:
			return 6
		case back[it.ID]:
			return 5
		case ready, kind == Reply:
			return 0
		case waiting, kind == Waiting:
			return 4
		case p == 1 || p == 2:
			return 0
		case kind == Judge:
			return 2
		case kind == Test:
			return 3
		}
		return 1
	}
	var walk func(items []*Item, place string)
	walk = func(items []*Item, place string) {
		for _, it := range items {
			if HoldsTasks(it) {
				name := it.Name()
				if place != "" {
					name = place + ": " + name
				}
				walk(it.Children, name)
			} else {
				s := &out[section(it)]
				s.Tasks = append(s.Tasks, NextTask{it, place})
			}
		}
	}
	walk(items, "")
	rank := func(t NextTask) int {
		if p := prio[t.It.ID]; p > 0 {
			return p
		}
		return 6
	}
	for i := range out {
		slices.SortStableFunc(out[i].Tasks, func(a, b NextTask) int { return rank(a) - rank(b) })
	}
	return slices.DeleteFunc(out, func(s NextSection) bool { return len(s.Tasks) == 0 })
}

// HoldsTasks is whether an item is a theme or a group, not a task.
func HoldsTasks(it *Item) bool {
	return it.Group() || it.Depth == 0 && len(it.Children) > 0
}

// GroupsLast puts the groups after the tasks that are in none: a task after a group would look
// like one of its.
func GroupsLast(items []*Item) []*Item {
	out := slices.Clone(items)
	slices.SortStableFunc(out, func(a, b *Item) int {
		switch {
		case a.Group() == b.Group():
			return 0
		case a.Group():
			return 1
		}
		return -1
	})
	return out
}

var (
	keyAtEnd = regexp.MustCompile(`\s+[-–—]\s+` + Key.String() + `$`)
	dashes   = regexp.MustCompile(`\s+[-–—](\s+[-–—]\s)`)
	dashEnd  = regexp.MustCompile(`[\s,]+[-–—]?\s*$`)
)

// Bare is a task's text without the merge requests and Jira keys that are shown as buttons.
func Bare(text string) string {
	if MR.MatchString(text) {
		text = dashes.ReplaceAllString(strings.Join(strings.Fields(MR.ReplaceAllString(text, " ")), " "), "$1")
	}
	for keyAtEnd.MatchString(text) {
		text = keyAtEnd.ReplaceAllString(text, "")
	}
	return dashEnd.ReplaceAllString(text, "")
}

// idTag is " ^k3f9", the item's ID as the Terminus MCP's tools know it; "" if it has none.
func idTag(it *Item) string {
	if it.ID == "" {
		return ""
	}
	return " ^" + it.ID
}

// Capital starts a theme with a Capital letter, unless its first word is not a plain lowercase
// word: a name written otherwise ("iPhone"), or a file or a site ("go.mod", "ninozaur.com").
func Capital(name string) string {
	word, _, _ := strings.Cut(name, " ")
	word = strings.TrimRight(word, ":,")
	if word == "" || strings.IndexFunc(word, func(r rune) bool { return !unicode.IsLower(r) && r != '-' }) >= 0 {
		return name
	}
	r, n := utf8.DecodeRuneInString(name)
	return string(unicode.ToUpper(r)) + name[n:]
}

// WholeTheme is whether an item, under theme ("" for none), is a theme or a group: its tasks are the work.
func WholeTheme(it *Item, theme string) bool {
	return theme == "" && it.Depth == 0 && len(it.Children) > 0 || it.Group()
}

// workText is what a session for a task (or a theme) starts with: its brief, and a question.
func (t *Compiler) WorkText(it *Item, theme string) string {
	ask := "What should I do next?"
	if WholeTheme(it, theme) {
		ask = "What should I do first?"
	}
	return t.Brief(it, theme) + "\n\n" + ask
}

// brief is what a session started for a task is told.
func (t *Compiler) Brief(it *Item, theme string) string {
	var out []string
	var subs func(it *Item, depth int)
	subs = func(it *Item, depth int) {
		for _, c := range it.Children {
			line := strings.Repeat("  ", depth) + "- " + c.Text + idTag(c)
			if c.Done {
				line += " (done)"
			}
			out = append(out, line)
			subs(c, depth+1)
		}
	}
	// All of them, also those that aren't shown.
	var find func(items []*Item) *Item
	find = func(items []*Item) *Item {
		for _, i := range items {
			if i.Line == it.Line && i.Text == it.Text {
				return i
			}
			if f := find(i.Children); f != nil {
				return f
			}
		}
		return nil
	}
	if whole := find(Parse(t.Text())); whole != nil {
		it = whole
	}
	whole := WholeTheme(it, theme) // with all its tasks
	switch {
	case whole:
		out = append(out, "Work on the tasks of the theme"+idTag(it)+" from my to-do list: "+strings.TrimSuffix(it.Text, ":"), "Its tasks:")
		subs(it, 0)
	default:
		out = append(out, "Work on the task"+idTag(it)+" from my to-do list: "+it.Text)
		if theme != "" {
			out = append(out, "It is under: "+theme)
		}
		if len(it.Children) > 0 {
			out = append(out, "Its subitems:")
			subs(it, 0)
		}
	}
	if why, at := t.NotDoneWhy(it); why != "" {
		out = append(out, "A check on "+at.Format("2 Jan")+" found it not done yet: "+why)
	}
	text := it.Text
	if whole {
		var all []string // the Jira tasks of all of them
		var walk func([]*Item)
		walk = func(items []*Item) {
			for _, c := range items {
				all = append(all, c.Text)
				walk(c.Children)
			}
		}
		walk([]*Item{it})
		text = strings.Join(all, "\n")
	}
	for _, key := range slices.Compact(slices.Sorted(slices.Values(Key.FindAllString(text, -1)))) {
		if i := t.Issue(key); i != nil {
			out = append(out, fmt.Sprintf("Jira %s: %s (%s)", key, i.Summary, i.URL))
		}
	}
	return strings.Join(out, "\n")
}

// Issue is the user's Jira task with this key; nil if it isn't one of theirs.
func (t *Compiler) Issue(key string) *Issue {
	if i := slices.IndexFunc(t.Issues, func(i Issue) bool { return i.Key == key }); i >= 0 {
		return &t.Issues[i]
	}
	return nil
}

// Link is a Jira task or a merge request that a task names.
type Link struct {
	Name  string `json:"name"`
	URL   string `json:"url,omitempty"`
	About string `json:"about,omitempty"`
	State string `json:"state,omitempty"` // task-new, task-started, task-done, mr-opened, mr-merged, mr-closed; "": not known
}

// Links are those of a text.
func (t *Compiler) Links(text string) (out []Link) {
	add := func(k Link) {
		if !slices.ContainsFunc(out, func(o Link) bool { return o.Name == k.Name }) {
			out = append(out, k)
		}
	}
	rest := MR.ReplaceAllString(text, " ")
	for _, key := range Key.FindAllString(rest, -1) {
		if i := t.Issue(key); i != nil {
			state := "task-started"
			if s := t.Stage(*i); s != "" {
				state = "task-" + s
			}
			add(Link{key, i.URL, i.Summary + "\n" + i.Status.Name + " · open in the browser", state})
		} else if strings.HasSuffix(strings.TrimSpace(rest), key) { // finished, or someone else's
			url := ""
			for _, i := range t.Issues {
				if at := strings.LastIndex(i.URL, "/"); at > 0 {
					url = i.URL[:at+1] + key
				}
			}
			add(Link{key, url, "Open in the browser", ""})
		}
	}
	for _, m := range MR.FindAllStringSubmatch(text, -1) {
		mr := t.State.MRs[mrName(m)]
		state, icon := map[string]string{"opened": "Open", "merged": "Merged", "closed": "Closed"}[mr.State], ""
		if state != "" {
			icon = "mr-" + mr.State
		}
		if mr.Draft && mr.State == "opened" {
			state = "Draft"
		}
		add(Link{m[1][strings.LastIndex(m[1], "/")+1:] + " !" + m[2], m[0], strings.TrimSpace(mr.Title + "\n" + strings.TrimPrefix(state+" · "+mrName(m), " · ")), icon})
	}
	return out
}

type FeedCard struct {
	FeedTopic
	Items []FeedItem
	Parts []FeedPart
}

type FeedPart struct {
	Title string // "" for a thing on its own
	Items []FeedItem
}

// FeedCards are the topics of these things, in their order (the starred, then the newest
// first), and the things that aren't sorted.
func FeedCards(items []FeedItem, topics map[string]FeedTopic) (cards []*FeedCard, loose []FeedItem) {
	by := map[string]*FeedCard{}
	for _, it := range items {
		tp, ok := topics[it.Topic]
		if !ok {
			loose = append(loose, it)
			continue
		}
		c := by[it.Topic]
		if c == nil {
			c = &FeedCard{FeedTopic: tp}
			by[it.Topic] = c
			cards = append(cards, c)
		}
		c.Items = append(c.Items, it)
		i := -1
		if it.Part != "" {
			i = slices.IndexFunc(c.Parts, func(p FeedPart) bool { return p.Title == it.Part })
		}
		if i < 0 {
			c.Parts = append(c.Parts, FeedPart{Title: it.Part})
			i = len(c.Parts) - 1
		}
		c.Parts[i].Items = append(c.Parts[i].Items, it)
	}
	return cards, loose
}

// OpenOnly leaves out done items, and themes and groups that have nothing open.
func OpenOnly(items []*Item) (out []*Item) {
	for _, it := range items {
		if it.Done || HoldsTasks(it) && it.OpenTasks() == 0 {
			continue
		}
		c := *it
		c.Children = OpenOnly(it.Children)
		out = append(out, &c)
	}
	return out
}
