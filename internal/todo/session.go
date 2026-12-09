package todo

import (
	"path/filepath"
	"regexp"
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
				out[same(it.Text)] = true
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
// said of the items still in the list.
func (s *State) takeSources(said, file string) {
	in := map[string]bool{}
	var walk func([]*Item)
	walk = func(items []*Item) {
		for _, it := range items {
			in[same(it.Text)] = true
			walk(it.Children)
		}
	}
	walk(Parse(file))
	out := map[string][]string{}
	for text, ids := range s.Sources {
		if in[text] {
			out[text] = ids
		}
	}
	for _, line := range lines(said) {
		m := sourceRE.FindStringSubmatch(line)
		if m == nil || !in[same(m[1])] {
			continue
		}
		key := same(m[1])
		for _, id := range strings.FieldsFunc(m[2], func(r rune) bool { return r == ' ' || r == ',' || r == '\t' }) {
			if !strings.Contains(strings.Join(out[key], " "), id) {
				out[key] = append(out[key], id)
			}
		}
	}
	s.Sources = out
}

// Stamp notes when each item of the list was first seen (by its text); it forgets the items
// that left. Changed: something to save.
func (s *State) Stamp(items []*Item, now time.Time) (changed bool) {
	seen := map[string]float64{}
	var walk func([]*Item)
	walk = func(items []*Item) {
		for _, it := range items {
			key := same(it.Text)
			if at, ok := s.Seen[key]; ok {
				seen[key] = at
			} else {
				seen[key], changed = stamp(now), true
			}
			walk(it.Children)
		}
	}
	walk(items)
	changed = changed || len(seen) != len(s.Seen)
	s.Seen = seen
	return changed
}
