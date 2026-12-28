package shared

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"claude-terminus/internal/claude"
)

// Diff is what differs between an item here and there, file by file: "-" is only here, "+" only there.
func Diff(name string, here, there *Content) (out []claude.Change) {
	files := func(c *Content) map[string][]byte {
		m := map[string][]byte{}
		if c == nil {
			return m
		}
		if c.Setting != nil {
			var b bytes.Buffer
			json.Indent(&b, bytes.TrimSpace(c.Setting), "", "  ")
			m[""] = b.Bytes()
		}
		for _, f := range c.Files {
			m[f.Path] = f.Data
		}
		return m
	}
	a, b := files(here), files(there)
	paths := []string{}
	for _, m := range []map[string][]byte{a, b} {
		for p := range m {
			if !slices.Contains(paths, p) {
				paths = append(paths, p)
			}
		}
	}
	slices.Sort(paths)
	for _, p := range paths {
		x, inA := a[p]
		y, inB := b[p]
		if inA && inB && bytes.Equal(x, y) {
			continue
		}
		c := claude.Change{Path: strings.TrimSuffix(name+"/"+p, "/")}
		if !utf8.Valid(x) || !utf8.Valid(y) {
			c.Hunks = []claude.Hunk{{Lines: []string{" (not a text)"}}}
		} else {
			c.Hunks = hunks(lines(x), lines(y))
		}
		out = append(out, c)
	}
	return out
}

func lines(data []byte) []string {
	if len(data) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

const around = 3 // lines that are the same, before and after

func hunks(a, b []string) (out []claude.Hunk) {
	start := 0
	for start < len(a) && start < len(b) && a[start] == b[start] {
		start++
	}
	enda, endb := len(a), len(b)
	for enda > start && endb > start && a[enda-1] == b[endb-1] {
		enda, endb = enda-1, endb-1
	}
	x, y := a[start:enda], b[start:endb]
	// long[i][j] is how many lines x[i:] and y[j:] have in common, in order.
	var long [][]int32
	if len(x)*len(y) < 4_000_000 {
		long = make([][]int32, len(x)+1)
		for i := range long {
			long[i] = make([]int32, len(y)+1)
		}
		for i := len(x) - 1; i >= 0; i-- {
			for j := len(y) - 1; j >= 0; j-- {
				if x[i] == y[j] {
					long[i][j] = long[i+1][j+1] + 1
				} else {
					long[i][j] = max(long[i+1][j], long[i][j+1])
				}
			}
		}
	}
	type line struct {
		kind byte
		text string
	}
	var all []line
	for _, l := range a[:start] {
		all = append(all, line{' ', l})
	}
	i, j := 0, 0
	for i < len(x) || j < len(y) {
		switch {
		case long != nil && i < len(x) && j < len(y) && x[i] == y[j]:
			all = append(all, line{' ', x[i]})
			i, j = i+1, j+1
		case i < len(x) && (long == nil || j == len(y) || long[i+1][j] >= long[i][j+1]):
			all = append(all, line{'-', x[i]})
			i++
		default:
			all = append(all, line{'+', y[j]})
			j++
		}
	}
	for _, l := range a[enda:] {
		all = append(all, line{' ', l})
	}
	near := make([]bool, len(all))
	for n, l := range all {
		if l.kind != ' ' {
			for m := max(0, n-around); m <= min(len(all)-1, n+around); m++ {
				near[m] = true
			}
		}
	}
	var h *claude.Hunk
	na, nb := 1, 1
	for n, l := range all {
		if !near[n] {
			h = nil
		} else {
			if h == nil {
				out = append(out, claude.Hunk{OldStart: na, NewStart: nb})
				h = &out[len(out)-1]
			}
			h.Lines = append(h.Lines, string(l.kind)+l.text)
			if l.kind != '+' {
				h.OldLines++
			}
			if l.kind != '-' {
				h.NewLines++
			}
		}
		if l.kind != '+' {
			na++
		}
		if l.kind != '-' {
			nb++
		}
	}
	return out
}
