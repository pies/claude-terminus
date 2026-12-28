package todo

import (
	"errors"
	"strings"
	"time"
)

// The app's Edit dialog: a task's text, its theme, and where it came from.

// moveTo puts an item, with its subitems, at the end of a theme (found by its name); "" puts it
// on top of the list, on its own. false: the list has no such item or theme.
func moveTo(text, id, theme string) (string, bool) {
	all := lines(text)
	at, depth := -1, 0
	for n, l := range all {
		if m := lineRE.FindStringSubmatch(tidy(l)); m != nil && m[4] == id {
			at, depth = n, len(m[1])
			break
		}
	}
	if at < 0 {
		return text, false
	}
	end := at + 1
	for end < len(all) && strings.TrimSpace(all[end]) != "" && len(all[end])-len(strings.TrimLeft(all[end], " ")) > depth {
		end++
	}
	block := append([]string{}, all[at:end]...)
	rest := append(append([]string{}, all[:at]...), all[end:]...)
	shift := func(by int) {
		for i, l := range block {
			l = tidy(l)
			if by >= 0 {
				block[i] = strings.Repeat(" ", by) + l
			} else {
				block[i] = l[min(-by, len(l)-len(strings.TrimLeft(l, " "))):]
			}
		}
	}
	if theme == "" {
		shift(-depth)
		return strings.Join(block, "\n") + "\n\n" + strings.Join(rest, "\n") + "\n", true
	}
	p, ok := findPlace(rest, theme)
	if !ok {
		return text, false
	}
	shift(p.depth + 2 - depth)
	out := append(append(append([]string{}, rest[:p.end]...), block...), rest[p.end:]...)
	return strings.Join(out, "\n") + "\n", true
}

// place is a theme or a group, where tasks can go.
type place struct {
	name string // with the theme and groups it is in: "Podcasts: In the car"
	own  string // its own: "In the car"
	id   string
	end  int // the line after its last item
	depth,
	items int
}

func places(all []string) (out []place) {
	var walk func(items []*Item, in string)
	walk = func(items []*Item, in string) {
		for _, it := range items {
			if it.Depth > 0 && !it.Group() {
				continue
			}
			p := place{name: in + it.Name(), own: it.Name(), id: it.ID, end: it.Line + 1, depth: it.Depth, items: len(it.Children)}
			for p.end < len(all) && strings.TrimSpace(all[p.end]) != "" && len(tidy(all[p.end]))-len(strings.TrimLeft(tidy(all[p.end]), " ")) > it.Depth {
				p.end++
			}
			out = append(out, p)
			walk(it.Children, p.name+": ")
		}
	}
	walk(Parse(strings.Join(all, "\n")), "")
	return out
}

// findPlace finds a theme or group by its name, in full or its own; a theme comes first.
func findPlace(all []string, name string) (place, bool) {
	name = strings.TrimSuffix(strings.TrimSpace(name), ":")
	found := places(all)
	for _, p := range found {
		if strings.EqualFold(p.name, name) {
			return p, true
		}
	}
	for _, p := range found {
		if strings.EqualFold(p.own, name) {
			return p, true
		}
	}
	return place{}, false
}

// Places are the names of the themes with tasks and of the groups, without the item with this ID.
func Places(text, without string) (out []string) {
	for _, p := range places(lines(text)) {
		if p.items > 0 && (without == "" || p.id != without) {
			out = append(out, p.name)
		}
	}
	return out
}

// EditItem gives an item a new text ("title | details", its keys and links), moves it to
// another theme (by its name; "" for none) when theme isn't the one it is under, and says where
// it came from.
func (t *Compiler) EditItem(id, text, from, theme string, o Origin) error {
	defer t.tell("EditItem", id, text, from, theme, o)()
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return errors.New("the task has no text")
	}
	list, ok := changeItem(t.Text(), id, func(mark, _ string) (string, string) { return mark, text })
	if !ok {
		return errors.New("the task is no longer on the list")
	}
	if !strings.EqualFold(strings.TrimSpace(theme), strings.TrimSpace(from)) {
		if list, ok = moveTo(list, id, theme); !ok {
			return errors.New("the list has no theme " + theme)
		}
	}
	if err := t.keep(list); err != nil {
		return err
	}
	if t.store != nil {
		o.Who, o.Via, o.Link = clean(o.Who), clean(o.Via), clean(o.Link)
		if err := t.store.setOrigin(id, o); err != nil {
			return err
		}
	}
	t.version++
	t.Changed()
	return nil
}

// addUnder puts a subtask under an item (by its ID), after its other subitems. false: the list
// has no such item.
func addUnder(text, id, task string) (string, bool) {
	all := lines(text)
	for n, l := range all {
		m := lineRE.FindStringSubmatch(tidy(l))
		if m == nil || m[4] != id {
			continue
		}
		depth := len(m[1])
		end := n + 1
		for end < len(all) && strings.TrimSpace(all[end]) != "" && len(all[end])-len(strings.TrimLeft(all[end], " ")) > depth {
			end++
		}
		line := strings.Repeat(" ", depth+2) + "- " + strings.Join(strings.Fields(task), " ")
		out := append(append(append([]string{}, all[:end]...), line), all[end:]...)
		return strings.Join(out, "\n") + "\n", true
	}
	return text, false
}

// AddUnder puts a subtask, the user's own, under a task; Claude keeps it there. It gives the
// subtask's ID.
func (t *Compiler) AddUnder(parent *Item, text string) (string, error) {
	defer t.tell("AddUnder", parent, text)()
	if text = strings.Join(strings.Fields(text), " "); text == "" {
		return "", errors.New("the subtask has no text")
	}
	id := newID()
	list, ok := addUnder(t.Text(), parent.ID, text+idTail(id))
	if !ok {
		return "", errors.New("the task is no longer on the list")
	}
	under, _ := Split(parent.Text)
	t.State.Added = append(t.State.Added, Entry{Text: text, At: stamp(time.Now()), Under: under})
	t.save()
	t.write(list)
	return id, nil
}
