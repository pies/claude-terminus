package todo

import (
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"claude-terminus/internal/claude"
)

// CLI is "claude-terminus todo …": how sessions read the list and change it, now that it is
// kept in a database and not in a file. It works on the database itself, the app running or
// not; the app sees the change at once.
func CLI(args []string, cwd string, out, errs io.Writer) int {
	usage := func() {
		fmt.Fprint(errs, `claude-terminus todo [--dir DIR | --project NAME] COMMAND
  list                     the list, with each item's ID (" ^k3f9")
  add [--under THEME] TEXT a task: under a theme, else on top, where the next update puts it
  edit ID TEXT             new text for an item ("title | details", Jira keys, links)
  done ID                  tick an item
The list is the one of the project whose folder DIR (else the current folder) is in, else
the app's. Sessions pass their working folder as --dir, as the shell may be elsewhere.
`)
	}
	flags := flag.NewFlagSet("todo", flag.ContinueOnError)
	flags.SetOutput(errs)
	flags.Usage = usage
	name := flags.String("project", "", "the project whose list it is")
	dir := flags.String("dir", "", "the session's folder, to find its project")
	if flags.Parse(args) != nil {
		return 2
	}
	if *dir != "" {
		if abs, err := filepath.Abs(*dir); err == nil {
			cwd = abs
		}
	}
	cfg := listFor(*name, cwd)
	if cfg == nil || cfg.Target == "" {
		fmt.Fprintln(errs, "claude-terminus todo: there is no to-do list here")
		return 1
	}
	t := &Compiler{Config: cfg}
	s, err := openStore(filepath.Join(t.dir(), "todo.db"))
	if err != nil {
		fmt.Fprintln(errs, "claude-terminus todo:", err)
		return 1
	}
	defer s.close()
	text, err := s.load()
	if err != nil {
		fmt.Fprintln(errs, "claude-terminus todo:", err)
		return 1
	}
	rest := flags.Args()
	if len(rest) == 0 {
		usage()
		return 2
	}
	var changed string
	switch cmd := rest[0]; {
	case cmd == "list" && len(rest) == 1:
		fmt.Fprint(out, text)
		return 0
	case cmd == "add":
		f := flag.NewFlagSet("add", flag.ContinueOnError)
		f.SetOutput(errs)
		under := f.String("under", "", "the theme")
		if f.Parse(rest[1:]) != nil || f.NArg() == 0 {
			usage()
			return 2
		}
		changed = addTo(text, *under, strings.Join(f.Args(), " "))
	case (cmd == "edit" && len(rest) >= 3) || (cmd == "done" && len(rest) == 2):
		id := strings.TrimPrefix(rest[1], "^")
		var ok bool
		changed, ok = changeItem(text, id, func(mark, line string) (string, string) {
			if cmd == "done" {
				return "+", line
			}
			return mark, strings.Join(strings.Fields(strings.Join(rest[2:], " ")), " ")
		})
		if !ok {
			fmt.Fprintln(errs, "claude-terminus todo: no item has the ID", id)
			return 1
		}
	default:
		usage()
		return 2
	}
	changed, _ = withIDs(changed, newID)
	if err := s.save(changed); err != nil {
		fmt.Fprintln(errs, "claude-terminus todo:", err)
		return 1
	}
	return 0
}

// listFor is the list of the named project, else of the project whose folder cwd is in, else
// the app's.
func listFor(name, cwd string) *Config {
	c := LoadConfig()
	var st struct {
		Windows []struct {
			Project *struct{ Name, Folder, Todo string } `json:"project"`
		} `json:"windows"`
		Closed []struct {
			Project *struct{ Name, Folder, Todo string } `json:"project"`
		} `json:"closed"`
	}
	claude.ReadJSON(filepath.Join(claude.StateHome(), "claude-terminus", "state.json"), &st)
	type proj = struct{ Name, Folder, Todo string }
	var all []*proj
	for _, w := range st.Windows {
		all = append(all, w.Project)
	}
	for _, w := range st.Closed {
		all = append(all, w.Project)
	}
	var best *proj
	for _, p := range all {
		if p == nil || p.Todo == "" {
			continue
		}
		if name != "" {
			if strings.EqualFold(p.Name, name) {
				best = p
			}
			continue
		}
		if p.Folder != "" && (cwd == p.Folder || strings.HasPrefix(cwd, p.Folder+"/")) && (best == nil || len(p.Folder) > len(best.Folder)) {
			best = p
		}
	}
	if best != nil {
		return c.ForProject(best.Name, best.Folder, best.Todo)
	}
	if name != "" {
		return nil
	}
	return c
}

// addTo puts a task under a theme (found by its name), or on top of the list.
func addTo(text, theme, task string) string {
	task = strings.Join(strings.Fields(task), " ")
	all := lines(text)
	if theme != "" {
		want := strings.ToLower(strings.TrimSpace(theme))
		for n, l := range all {
			m := lineRE.FindStringSubmatch(tidy(l))
			if m == nil || m[1] != "" {
				continue
			}
			name, _, _ := strings.Cut(m[3], " | ")
			name, _, _ = strings.Cut(name, " - ")
			if strings.ToLower(strings.TrimSpace(name)) != want {
				continue
			}
			end := n + 1
			for end < len(all) && strings.HasPrefix(all[end], " ") {
				end++
			}
			out := append(append(append([]string{}, all[:end]...), "  - "+task), all[end:]...)
			return strings.Join(out, "\n") + "\n"
		}
	}
	return "- " + task + "\n\n" + text
}

// changeItem changes the line of an item, by its ID: f gets its mark and text, and gives them
// back. It keeps its indent and ID.
func changeItem(text, id string, f func(mark, text string) (string, string)) (string, bool) {
	all := lines(text)
	for n, l := range all {
		m := lineRE.FindStringSubmatch(tidy(l))
		if m == nil || m[4] != id {
			continue
		}
		mark, line := f(m[2], m[3])
		all[n] = m[1] + mark + " " + line + idTail(id)
		return strings.Join(all, "\n") + "\n", true
	}
	return text, false
}
