// Package todo keeps a to-do list up to date with Claude: it compiles the list from the user's
// own notes, Jira, GitLab, and what happened in sessions and other notes.
//
// The list is a plain file: "- " an item, indented "- " a subitem, "+" instead of "-" done.
package todo

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
)

var (
	// "  - text ^k3f9": indent, mark, text and the item's ID (an Obsidian block ID), if it has one
	lineRE = regexp.MustCompile(`^( *)([-+]) (\S.*?)(?:\s+\^([a-z0-9]{4,8}))?$`)
	MR     = regexp.MustCompile(`https://gitlab\.com/([\w./-]+?)/-/merge_requests/(\d+)(?:[/#?][^\s)>\]"]*)?`)
	Key    = regexp.MustCompile(`\b[A-Z][A-Z0-9]+-\d+\b`)
)

type Item struct {
	Text     string // without the ID
	ID       string // what the app knows it by while its text changes; "" until it has one
	Done     bool
	Depth    int
	Line     int // its number in the file
	Children []*Item
}

// Split is an item's short title and its details: "title | details". An item without " | " is
// all title.
func Split(text string) (title, details string) {
	title, details, _ = strings.Cut(text, " | ")
	return strings.TrimSpace(title), strings.TrimSpace(details)
}

func tidy(line string) string {
	return strings.TrimRight(strings.ReplaceAll(line, "\t", "  "), " ")
}

func lines(text string) []string { return strings.Split(strings.TrimRight(text, "\n"), "\n") }

func Parse(text string) []*Item {
	var top, stack []*Item
	for n, raw := range lines(text) {
		m := lineRE.FindStringSubmatch(tidy(raw))
		if m == nil {
			continue
		}
		it := &Item{Text: m[3], ID: m[4], Done: m[2] == "+", Depth: len(m[1]), Line: n}
		for len(stack) > 0 && stack[len(stack)-1].Depth >= it.Depth {
			stack = stack[:len(stack)-1]
		}
		if len(stack) > 0 {
			p := stack[len(stack)-1]
			p.Children = append(p.Children, it)
		} else {
			top = append(top, it)
		}
		stack = append(stack, it)
	}
	return top
}

func (i *Item) Open() (n int) {
	for _, c := range i.Children {
		if !c.Done {
			n++
		}
	}
	return n
}

// Group is whether it is a heading inside a theme, with the tasks under it: its line ends with a
// colon.
func (i *Item) Group() bool {
	return i.Depth > 0 && len(i.Children) > 0 && strings.HasSuffix(i.Text, ":")
}

// Name is the title of a theme or group: without a theme's note, or a group's colon.
func (i *Item) Name() string {
	name, _ := Split(i.Text)
	name, _, _ = strings.Cut(name, " - ")
	return strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(name), ":"))
}

// OpenTasks is the number of open tasks of a theme or group, those of the groups in it too.
// Steps of a task don't count.
func (i *Item) OpenTasks() (n int) {
	for _, c := range i.Children {
		if c.Group() {
			n += c.OpenTasks()
		} else if !c.Done {
			n++
		}
	}
	return n
}

// OpenCount is the number of open tasks: those of each theme, and top-level ones without any.
func OpenCount(items []*Item) (n int) {
	for _, i := range items {
		if len(i.Children) > 0 {
			n += i.OpenTasks()
		} else if !i.Done {
			n++
		}
	}
	return n
}

// toggle ticks an item, or unticks it. The file may have changed since it was read.
func toggle(text string, it *Item) (string, bool) {
	all, mark, other := lines(text), "-", "+"
	if it.Done {
		mark, other = "+", "-"
	}
	is := func(n int) bool {
		if n >= len(all) {
			return false
		}
		m := lineRE.FindStringSubmatch(tidy(all[n]))
		return m != nil && m[2] == mark && m[3] == it.Text
	}
	n := it.Line
	if !is(n) {
		for n = 0; n < len(all) && !is(n); n++ {
		}
	}
	if n == len(all) {
		return text, false
	}
	all[n] = strings.Replace(all[n], mark, other, 1)
	return strings.Join(all, "\n") + "\n", true
}

// doneTexts are the items in the list that are ticked.
func doneTexts(text string) map[string]bool {
	out := map[string]bool{}
	for _, l := range lines(text) {
		if m := lineRE.FindStringSubmatch(l); m != nil && m[2] == "+" {
			out[m[3]] = true
		}
	}
	return out
}

// --- merge requests --------------------------------------------------------------------

// MergeRequest is what became of one. They are named "group/project!12".
type MergeRequest struct {
	State string `json:"state"` // opened, merged or closed
	Title string `json:"title"`
	Draft bool   `json:"draft"`
}

func mrName(m []string) string { return m[1] + "!" + m[2] }

func linksOf(text string) map[string]bool {
	out := map[string]bool{}
	for _, m := range MR.FindAllStringSubmatch(text, -1) {
		out[mrName(m)] = true
	}
	return out
}

func replaceLinks(text string, f func(link, name string) string) string {
	return MR.ReplaceAllStringFunc(text, func(l string) string { return f(l, mrName(MR.FindStringSubmatch(l))) })
}

// withStates says after each link what became of it, so that an old "MR open" doesn't mislead.
func withStates(text string, states map[string]string) string {
	return replaceLinks(text, func(l, name string) string {
		switch s := states[name]; s {
		case "":
			return l
		case "opened":
			return l + " [now: open]"
		default:
			return l + " [now: " + s + "]"
		}
	})
}

var openMR = regexp.MustCompile(`\b(MRs?\b.{0,20}?)\b(?:still )?open\b|\b(?:still )?open( MRs?)\b`)

// closeMerged turns "- spot MR open" into "spot MR merged" when all its links are merged.
func closeMerged(text string, mrs map[string]MergeRequest) string {
	all := lines(text)
	for n, line := range all {
		m, refs := lineRE.FindStringSubmatch(line), linksOf(line)
		if m == nil || m[2] != "-" || len(refs) == 0 {
			continue
		}
		merged := true
		for r := range refs {
			merged = merged && mrs[r].State == "merged"
		}
		said := openMR.ReplaceAllStringFunc(m[3], func(s string) string {
			g := openMR.FindStringSubmatch(s)
			if g[1] != "" {
				return g[1] + "merged"
			}
			return "merged" + g[2]
		})
		if merged && said != m[3] {
			mark := "-" // a task may still need a release, so it stays open; a subitem is done
			if len(m[1]) >= 4 {
				mark = "+"
			}
			all[n] = m[1] + mark + " " + said + idTail(m[4])
		}
	}
	return strings.Join(all, "\n") + "\n"
}

var (
	endDash = regexp.MustCompile(`\s+-\s*$`)
	gap     = regexp.MustCompile(`(\S)\s{2,}`)
)

// dropUnknownLinks leaves out merge requests that were not in the message: they are made up.
func dropUnknownLinks(text, sources string) string {
	known, all := linksOf(sources), lines(text)
	for n, line := range all {
		new := replaceLinks(line, func(l, name string) string {
			if known[name] {
				return l
			}
			return ""
		})
		if new != line {
			all[n] = endDash.ReplaceAllString(strings.TrimRight(gap.ReplaceAllString(new, "$1 "), " "), "")
		}
	}
	return strings.Join(all, "\n") + "\n"
}

// --- Claude's answer -------------------------------------------------------------------

var fence = regexp.MustCompile("^```\\w*\n|\n```$")

// part is what is between <tag> and </tag>.
func part(text, tag string) (string, bool) {
	_, rest, ok := strings.Cut(text, "<"+tag+">")
	body, _, ok2 := strings.Cut(rest, "</"+tag+">")
	return fence.ReplaceAllString(strings.Trim(body, "\n"), ""), ok && ok2
}

var hardIndent = regexp.MustCompile(`(?m)^(L\d+ *[=+] ?)?((?:&nbsp;| )+)([-+] )`)

// plainSpaces turns the hard spaces that Claude sometimes indents items with into plain ones.
// "&nbsp;" elsewhere in an item is its text.
func plainSpaces(said string) string {
	return hardIndent.ReplaceAllStringFunc(strings.ReplaceAll(said, " ", " "), func(s string) string {
		return strings.ReplaceAll(s, "&nbsp;", " ")
	})
}

var (
	twoDashesEdit = regexp.MustCompile(`(?m)^(L\d+ *[=+] +)[-+] ( *[-+] +\S)`)
	twoDashes     = regexp.MustCompile(`(?m)^( *)[-+] +([-+] +\S)`)
)

// oneDash takes out the dash that Claude sometimes puts before a whole item: "L7 + -   - text" is
// "L7 +   - text", with the indent that it meant. In a whole list the first dash is at the indent.
func oneDash(said string) string {
	return twoDashes.ReplaceAllString(twoDashesEdit.ReplaceAllString(said, "$1$2"), "$1$2")
}

var blanks = regexp.MustCompile(`\n{3,}`)

// checkFile tidies the new list, or says why it can't be a good one.
// most: how many times shorter than the old one it may be.
func checkFile(new, old string, most int) (string, error) {
	if strings.TrimSpace(new) == "" {
		return "", unusable("Claude's answer had no list in it")
	}
	count, before := 0, 0
	all, had := readFile(new), map[string]bool{}
	for _, l := range lines(old) {
		had[strings.TrimSpace(l)] = true
	}
	for n, l := range all {
		if goesRE.MatchString(l) && !had[strings.TrimSpace(l)] { // Claude's mark for one that goes, not a task
			ignored(l)
			all[n] = ""
		} else if l != "" {
			count++
		}
	}
	if count == 0 {
		return "", unusable("Claude's answer had no list in it")
	}
	for _, l := range lines(old) {
		if strings.TrimSpace(l) != "" {
			before++
		}
	}
	if before > 10 && count*most < before {
		return "", unusable("Claude's list lost too much (%d lines before, %d now)", before, count)
	}
	all = withoutEmptyGroups(all, old)
	return strings.Trim(blanks.ReplaceAllString(strings.Join(all, "\n"), "\n\n"), "\n") + "\n", nil
}

// withoutEmptyGroups leaves out the groups of the old list that have nothing in them any more:
// without tasks, one would look like a task.
func withoutEmptyGroups(all []string, old string) []string {
	groups := map[string]bool{}
	var walk func([]*Item)
	walk = func(items []*Item) {
		for _, it := range items {
			if it.Group() && it.ID != "" {
				groups[it.ID] = true
			}
			walk(it.Children)
		}
	}
	walk(Parse(old))
	drop := map[int]bool{}
	var look func([]*Item) bool // whether anything stays
	look = func(items []*Item) (stays bool) {
		for _, it := range items {
			if !look(it.Children) && groups[it.ID] && strings.HasSuffix(it.Text, ":") {
				drop[it.Line] = true
			} else {
				stays = true
			}
		}
		return stays
	}
	look(Parse(strings.Join(all, "\n")))
	var out []string
	for n, l := range all {
		if !drop[n] {
			out = append(out, l)
		}
	}
	return out
}

// addMissing puts Jira tasks that the answer left out at the end: none may get lost.
func addMissing(text string, issues []Issue) string {
	have := map[string]bool{}
	for _, k := range Key.FindAllString(text, -1) {
		have[k] = true
	}
	var add []string
	for _, i := range issues {
		if !have[i.Key] {
			add = append(add, "  - "+strings.Join(strings.Fields(i.Summary), " ")+" - "+i.Key)
		}
	}
	if len(add) == 0 {
		return text
	}
	return text + "\n- Other Jira tasks\n" + strings.Join(add, "\n") + "\n"
}

// changedLines is what was taken out of a text ("-") and put in ("+").
func changedLines(old, new string) string {
	a, b := lines(old), lines(new)
	long := make([][]int, len(a)+1) // of the common lines from there on
	for i := range long {
		long[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				long[i][j] = long[i+1][j+1] + 1
			} else {
				long[i][j] = max(long[i+1][j], long[i][j+1])
			}
		}
	}
	var out []string
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			i, j = i+1, j+1
		case j == len(b) || i < len(a) && long[i+1][j] >= long[i][j+1]:
			out = append(out, "-"+a[i])
			i++
		default:
			out = append(out, "+"+b[j])
			j++
		}
	}
	return strings.Join(out, "\n")
}

func sorted(set map[string]bool) []string { return slices.Sorted(maps.Keys(set)) }

// numbered is the list as the message shows it: its lines with their numbers, for the edits.
func numbered(text string) string {
	if strings.TrimSpace(text) == "" || strings.HasPrefix(text, "(empty") {
		return text
	}
	var out []string
	for n, l := range lines(text) {
		if strings.TrimSpace(l) != "" {
			out = append(out, fmt.Sprintf("L%d %s", n+1, l))
		}
	}
	return strings.Join(out, "\n")
}

// applyEdits changes the list as Claude said: "L12 = - text" puts a new text on line 12,
// "L13 x" drops line 13, "L14 + - text" adds a line after line 14. The lines are numbered as in
// the message. A blank line goes before each top-level item, and nowhere else.
func applyEdits(old, edits string) (string, error) {
	all := lines(old)
	if strings.TrimSpace(old) == "" {
		all = nil
	}
	set, drop, add := map[int]string{}, map[int]bool{}, map[int][]string{}
	said, read := 0, 0
	after := 0 // the line that got a new one last: what has no number goes on with it
	for _, e := range lines(edits) {
		if t := strings.Trim(plainLine(e), " .-*"); t == "" || strings.EqualFold(t, "none") || strings.EqualFold(t, "none if nothing changes") {
			continue
		}
		said++
		changes := readChange(e, len(all))
		if item, marked, ok := readItem(e); len(changes) == 0 && marked && ok && len(add[after]) > 0 && !startRE.MatchString(e) {
			changes = []change{{after, "+", item}}
		}
		if len(changes) == 0 {
			ignored(e)
			continue
		}
		read++
		for _, c := range changes {
			switch c.do {
			case "=":
				set[c.n] = c.text
			case "x":
				drop[c.n] = true
			case "+":
				after = c.n
				add[c.n] = append(add[c.n], c.text)
			}
		}
	}
	if said > 0 && read == 0 {
		return "", unusable("Claude's answer has no change the app can read: %.80s", strings.TrimSpace(edits))
	}
	var out []string
	keep := func(l string) {
		if strings.TrimSpace(l) == "" {
			return
		}
		if !strings.HasPrefix(l, " ") && len(out) > 0 {
			out = append(out, "")
		}
		out = append(out, l)
	}
	for _, l := range add[0] {
		keep(l)
	}
	for i, l := range all {
		n := i + 1
		if text, ok := set[n]; ok {
			if !strings.HasPrefix(text, " ") { // it keeps its place unless said otherwise
				text = l[:len(l)-len(strings.TrimLeft(l, " "))] + text
			}
			if old, new := lineRE.FindStringSubmatch(tidy(l)), lineRE.FindStringSubmatch(tidy(text)); old != nil && new != nil && old[4] != "" && new[4] == "" {
				text += idTail(old[4]) // and its ID
			}
			l = text
		}
		if !drop[n] {
			keep(l)
		}
		for k, a := range add[n] {
			// A new line without an indent between a theme and its tasks would take them from
			// it: it goes in among them.
			if !strings.HasPrefix(a, " ") {
				a = nextIndent(all, n, set, drop) + a
			}
			// One after a theme's last task, that reads as a task and not a theme, is its last
			// task: else it would stand alone, under "Other tasks". One with new tasks under it is a theme.
			parent := k+1 < len(add[n]) && strings.HasPrefix(add[n][k+1], " ")
			if !strings.HasPrefix(a, " ") && len(out) > 0 && strings.HasPrefix(out[len(out)-1], " ") && !parent && !themeLike(a) {
				a = "  " + a
			}
			keep(a)
		}
	}
	return strings.Join(out, "\n") + "\n", nil
}

// themeLike says whether a top-level line reads as a theme: a short name, without details.
func themeLike(line string) bool {
	m := lineRE.FindStringSubmatch(tidy(line))
	if m == nil {
		return true
	}
	return !strings.Contains(m[3], " | ") && len(strings.Fields(m[3])) <= 3
}

// nextIndent is the indent of the line that stays after line n.
func nextIndent(all []string, n int, set map[int]string, drop map[int]bool) string {
	for j := n + 1; j <= len(all); j++ {
		l := all[j-1]
		if drop[j] || strings.TrimSpace(l) == "" {
			continue
		}
		if text, ok := set[j]; ok && strings.HasPrefix(text, " ") {
			l = text
		}
		return l[:len(l)-len(strings.TrimLeft(l, " "))]
	}
	return ""
}

// --- IDs ---------------------------------------------------------------------------------

func idTail(id string) string {
	if id == "" {
		return ""
	}
	return " ^" + id
}

// Key is what the app keeps of an item under: its ID, else its text.
func KeyOf(it *Item) string {
	if it.ID != "" {
		return "^" + it.ID
	}
	return same(it.Text)
}

// withIDs gives an ID to each item that has none. Changed: some had none.
func withIDs(text string, random func() string) (string, bool) {
	all, have := lines(text), map[string]bool{}
	for _, l := range all {
		if m := lineRE.FindStringSubmatch(tidy(l)); m != nil && m[4] != "" {
			have[m[4]] = true
		}
	}
	changed, used := false, map[string]bool{}
	for n, l := range all {
		m := lineRE.FindStringSubmatch(tidy(l))
		if m == nil {
			continue
		}
		if m[4] != "" && !used[m[4]] {
			used[m[4]] = true
			continue
		}
		id := random() // none yet, or the one of a line before (copied with it)
		for have[id] {
			id = random()
		}
		have[id], used[id], changed = true, true, true
		if m[4] != "" {
			l = strings.TrimSuffix(strings.TrimRight(l, " "), idTail(m[4]))
		}
		all[n] = strings.TrimRight(l, " ") + idTail(id)
	}
	if !changed {
		return text, false
	}
	return strings.Join(all, "\n") + "\n", true
}

// newID is a short random ID: 4 letters or digits.
func newID() string {
	const chars = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, 4)
	for i := range b {
		b[i] = chars[rand.IntN(len(chars))]
	}
	return string(b)
}
