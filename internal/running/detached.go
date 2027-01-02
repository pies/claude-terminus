package running

import (
	"cmp"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// A session can start a program that is not its child: detached (nohup, setsid) or as a service
// (systemd-run). Such a program is the system's child, and uses as much as any other.

// origin is what tells whose such a program is.
type origin struct {
	pid     int    // of the claude that started it, if its environment says so
	session string // the same, by ID: claude may have been started again since
	folder  string // that a temporary service works in
}

// detached adds them to the children of their sessions. Those of a service don't say who started
// it: it counts for the session in whose folder it works.
func (r *Reader) detached(all map[int]*process, children map[int][]*process, found map[int]*Session) {
	known := map[string]origin{}
	home, _ := os.UserHomeDir()
	for _, p := range all {
		if found[p.pid] != nil || !p.orphan(all[p.parent]) {
			continue
		}
		o, ok := r.origins[p.key()]
		if !ok {
			if o, ok = p.origin(); !ok {
				continue // it is only starting
			}
		}
		known[p.key()] = o
		if s := o.of(p, found, home); s != nil {
			children[s.Pid] = append(children[s.Pid], p)
		}
	}
	r.origins = known
}

// of is the session it belongs to, or nil.
func (o origin) of(p *process, found map[int]*Session, home string) *Session {
	if s := found[o.pid]; s != nil && (o.session == "" || s.ID == o.session) {
		return s
	}
	var best *Session
	for _, pid := range slices.Sorted(maps.Keys(found)) {
		s := found[pid]
		switch {
		case o.session != "":
			if s.ID == o.session {
				return s
			}
		case o.folder == "" || s.Cwd == "" || s.Cwd == home || !within(o.folder, s.Cwd):
		case best == nil || o.better(p, s, best):
			best = s
		}
	}
	return best
}

// better: the nearest folder counts, then who was there already, then who came last.
func (o origin) better(p *process, a, b *Session) bool {
	before := func(s *Session) int {
		if older(s.start, p.start) {
			return 1
		}
		return 0
	}
	return cmp.Or(len(filepath.Clean(a.Cwd))-len(filepath.Clean(b.Cwd)), before(a)-before(b), a.Since.Compare(b.Since)) > 0
}

// older is whether one process started before the other, as far as the system's numbers say.
func older(a, b string) bool {
	x, err1 := strconv.ParseInt(a, 10, 64)
	y, err2 := strconv.ParseInt(b, 10, 64)
	return err1 == nil && err2 == nil && x < y
}

func within(path, folder string) bool {
	in, err := filepath.Rel(folder, path)
	return err == nil && filepath.IsLocal(in)
}

// startedBy reads it from what Claude Code gives the programs it starts.
func startedBy(env map[string]string) (o origin) {
	if o.session = env["CLAUDE_CODE_SESSION_ID"]; o.session != "" {
		o.pid, _ = strconv.Atoi(env["CLAUDE_PID"])
	}
	return o
}

// temporary is whether a control group is that of a service which systemd-run made: not an app's,
// nor one that is installed.
func temporary(group string, made func(unit string) bool) bool {
	unit := filepath.Base(strings.TrimSpace(group))
	return strings.HasSuffix(unit, ".service") && !strings.HasPrefix(unit, "app-") && made(unit)
}
