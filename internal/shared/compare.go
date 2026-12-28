package shared

import (
	"cmp"
	"slices"
	"strings"
)

// Change is an item that two computers don't have the same.
type Change struct {
	Name   string `json:"name"`
	Here   string `json:"here,omitempty"` // its hash; "": it isn't there
	There  string `json:"there,omitempty"`
	Differ bool   `json:"differ,omitempty"` // both changed: the user says which to keep
	ToHere bool   `json:"toHere,omitempty"` // it was changed there, and comes here; else it goes there
}

// Gone is whether the change removes it.
func (c Change) Gone() bool {
	if c.ToHere {
		return c.There == ""
	}
	return c.Here == ""
}

// Compare says what to do, from what both had when they were the same last (base). It never takes a
// lot of removed items for the user's wish: a folder can be missing for another reason.
func Compare(here, there, base map[string]string) (out []Change) {
	unknown := func(m map[string]string, name string) bool {
		kind, _, _ := strings.Cut(name, "/")
		return m[name] == Unknown || m[kind+"/"] == Unknown
	}
	all := map[string]bool{}
	for _, m := range []map[string]string{here, there, base} {
		for name := range m {
			all[name] = true
		}
	}
	goneHere, goneThere := 0, 0
	for name := range all {
		a, b, was := here[name], there[name], base[name]
		if a == b || unknown(here, name) || unknown(there, name) || check(name) != nil {
			continue
		}
		c := Change{Name: name, Here: a, There: b}
		switch {
		case was == "" && a == "", was != "" && a == was:
			c.ToHere = true
		case was == "" && b == "", was != "" && b == was:
		default:
			c.Differ = true
		}
		if !c.Differ && c.Gone() {
			if c.ToHere {
				goneThere++
			} else {
				goneHere++
			}
		}
		out = append(out, c)
	}
	many := func(n int) bool { return n > 3 && n > len(base)/2 }
	for i, c := range out {
		if !c.Differ && c.Gone() && (c.ToHere && many(goneThere) || !c.ToHere && many(goneHere)) {
			out[i].Differ, out[i].ToHere = true, false
		}
	}
	slices.SortFunc(out, func(a, b Change) int { return cmp.Compare(a.Name, b.Name) })
	return out
}
