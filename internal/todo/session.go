package todo

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"claude-terminus/internal/claude"
)

// The list can show the items about one session first. Two ways tell which they are: the item
// and the session name the same Jira task, MR or folder (Shared), and the updates said the item
// came from the session (State.Sources). Each way that finds an item makes it more relevant.

// Same is an item's text as the session filters compare it.
func Same(text string) string { return same(text) }

// shortID is how the update's message names a session.
func shortID(id string) string { return id[:min(8, len(id))] }

// Shared finds the items that name what a session's talk names: a Jira task, a merge request,
// or the session's folder. Talk is what was said in it.
func Shared(items []*Item, talk, cwd string) map[string]bool {
	keys, mrs := map[string]bool{}, map[string]bool{}
	for _, k := range Key.FindAllString(talk, -1) {
		keys[k] = true
	}
	for _, m := range MR.FindAllStringSubmatch(talk, -1) {
		mrs[m[1]+"!"+m[2]] = true
	}
	var folder *regexp.Regexp
	if base := strings.ToLower(filepath.Base(cwd)); len(base) >= 3 && base != strings.ToLower(filepath.Base(claude.Home)) {
		folder = regexp.MustCompile(`(^|[^\w-])` + regexp.QuoteMeta(base) + `($|[^\w-])`)
	}
	out := map[string]bool{}
	var walk func([]*Item)
	walk = func(items []*Item) {
		for _, it := range items {
			hit := folder != nil && folder.MatchString(strings.ToLower(it.Text))
			for _, k := range Key.FindAllString(it.Text, -1) {
				hit = hit || keys[k]
			}
			for _, m := range MR.FindAllStringSubmatch(it.Text, -1) {
				hit = hit || mrs[m[1]+"!"+m[2]]
			}
			if hit {
				out[KeyOf(it)] = true
			}
			walk(it.Children)
		}
	}
	walk(items)
	return out
}

// FromSources are the items the updates said came from a session.
func (t *Compiler) FromSources(id string) map[string]bool {
	out := map[string]bool{}
	for text, ids := range t.State.Sources {
		for _, s := range ids {
			if s == shortID(id) {
				out[text] = true
			}
		}
	}
	return out
}

var sourceRE = regexp.MustCompile(`^\s*(?:[-+]\s+)?(.+?)\s*\|\s*([0-9a-f]{8}(?:[\s,]+[0-9a-f]{8})*)\s*$`)

// takeSources keeps what an update said of where the items came from, with what earlier ones
// said of the items still in the list. Claude names an item by its text, with its ID or without.
func (s *State) takeSources(said, file string) {
	keys := map[string]string{} // by text and by ID
	var walk func([]*Item)
	walk = func(items []*Item) {
		for _, it := range items {
			keys[same(it.Text)], keys[same(it.Text+idTail(it.ID))] = KeyOf(it), KeyOf(it)
			if it.ID != "" {
				keys["^"+it.ID] = KeyOf(it)
			}
			walk(it.Children)
		}
	}
	walk(Parse(file))
	in := map[string]bool{}
	for _, k := range keys {
		in[k] = true
	}
	out := map[string][]string{}
	for key, ids := range s.Sources {
		if in[key] {
			out[key] = ids
		}
	}
	for _, line := range lines(said) {
		m := sourceRE.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		key, ok := keys[same(m[1])]
		if id := idAtEnd.FindStringSubmatch(m[1]); !ok && id != nil {
			key, ok = keys["^"+id[1]]
		}
		if !ok {
			continue
		}
		for _, id := range strings.FieldsFunc(m[2], func(r rune) bool { return r == ' ' || r == ',' || r == '\t' }) {
			if !slices.Contains(out[key], id) {
				out[key] = append(out[key], id)
			}
		}
	}
	s.Sources = out
}

var idAtEnd = regexp.MustCompile(`\^([a-z0-9]{4,8})\s*$`)

// Stamp notes when each item of the list was first seen (by its ID, else its text); it forgets
// the items that left. An item reworded keeps its time: one known by its text before it had an
// ID, or a new one like one that left, takes that one's. Changed: something to save.
func (s *State) Stamp(items []*Item, now time.Time) (changed bool) {
	seen, texts, here := map[string]float64{}, map[string]string{}, map[string]bool{}
	var all []*Item
	var walk func([]*Item)
	walk = func(items []*Item) {
		for _, it := range items {
			here[KeyOf(it)] = true
			all = append(all, it)
			walk(it.Children)
		}
	}
	walk(items)
	textOf := func(key string) string {
		if t, ok := s.SeenText[key]; ok {
			return t
		}
		return key // known by its text
	}
	var left []string
	for key := range s.Seen {
		if !here[key] {
			left = append(left, key)
		}
	}
	slices.Sort(left)
	for _, it := range all {
		key := KeyOf(it)
		if it.ID != "" {
			texts[key] = same(it.Text)
			changed = changed || s.SeenText[key] != texts[key]
		}
		if at, ok := s.Seen[key]; ok {
			seen[key] = at
			continue
		}
		changed = true
		if at, ok := s.Seen[same(it.Text)]; ok { // from before it had an ID
			seen[key] = at
			continue
		}
		seen[key] = stamp(now)
		best := 0.0
		for _, old := range left {
			if l := alike(same(it.Text), textOf(old)); l > best {
				best, seen[key] = l, s.Seen[old]
			}
		}
	}
	changed = changed || len(seen) != len(s.Seen)
	s.Seen, s.SeenText = seen, texts
	return changed
}

var wordRE = regexp.MustCompile(`[\p{L}\p{N}][\p{L}\p{N}_.-]*[\p{L}\p{N}]`)

// alike says how much a task is like another (0 to 1): 1 with the same Jira task or merge
// request, else how many of its words the other has. Below a half, not at all.
func alike(text, other string) float64 { return tokensOf(text).alike(tokensOf(other)) }

// tokens are what alike compares of a task.
type tokens struct {
	keys, mrs []string
	words     map[string]bool // those longer than 3 letters
	all       map[string]bool
}

func tokensOf(text string) *tokens {
	t := &tokens{keys: Key.FindAllString(strings.ToUpper(text), -1), words: map[string]bool{}, all: map[string]bool{}}
	for _, m := range MR.FindAllStringSubmatch(text, -1) {
		t.mrs = append(t.mrs, m[1]+"!"+m[2])
	}
	for _, w := range wordRE.FindAllString(strings.ToLower(text), -1) {
		t.all[w] = true
		if len(w) > 3 {
			t.words[w] = true
		}
	}
	return t
}

func (t *tokens) alike(o *tokens) float64 {
	for _, k := range t.keys {
		if slices.Contains(o.keys, k) {
			return 1
		}
	}
	for _, m := range t.mrs {
		if slices.Contains(o.mrs, m) {
			return 1
		}
	}
	if len(t.words) < 2 {
		return 0
	}
	n := 0
	for w := range t.words {
		if o.all[w] {
			n++
		}
	}
	if l := float64(n) / float64(len(t.words)); l >= 0.5 {
		return l
	}
	return 0
}

// SeenFromHistory dates the items from the list's history once: each was there from the copy
// before the first that has it, or a task like it. It takes a while: outside the app's goroutine.
func (t *Compiler) SeenFromHistory(items []*Item) map[string]float64 {
	files := t.history()
	first := map[string]float64{} // each line of the copies, when it was there first
	for i, f := range files {
		name := filepath.Base(files[max(0, i-1)]) // written when the one before was replaced
		at, err := time.ParseInLocation("2006-01-02 15.04.05.000", strings.TrimSuffix(name, ".md"), time.Local)
		data, err2 := os.ReadFile(f)
		if err != nil || err2 != nil {
			continue
		}
		for _, l := range lines(string(data)) {
			if m := lineRE.FindStringSubmatch(tidy(l)); m != nil {
				if key := same(m[3]); first[key] == 0 || stamp(at) < first[key] {
					first[key] = stamp(at)
				}
			}
		}
	}
	type line struct {
		at float64
		t  *tokens
	}
	var known []line
	for key, at := range first {
		known = append(known, line{at, tokensOf(key)})
	}
	out := map[string]float64{}
	var walk func([]*Item)
	walk = func(items []*Item) {
		for _, it := range items {
			key := same(it.Text)
			at, mine := first[key], tokensOf(key)
			for _, l := range known {
				if (at == 0 || l.at < at) && mine.alike(l.t) > 0 {
					at = l.at
				}
			}
			if at > 0 {
				out[KeyOf(it)] = at
			}
			walk(it.Children)
		}
	}
	walk(items)
	return out
}
