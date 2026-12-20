package todo

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"claude-terminus/internal/claude"
)

// CLI is "terminus todo …": how you, scripts and sessions outside the app read the list
// and change it (sessions in the app have the Terminus MCP for it). It works on the database
// itself, the app running or not; the app sees the change at once.
func CLI(args []string, cwd string, out, errs io.Writer) int {
	usage := func() {
		fmt.Fprint(errs, `terminus todo [--dir DIR | --project NAME] COMMAND
  list                     the list, with each item's ID (" ^k3f9")
  add [--under THEME] TEXT a task: under a theme, else on top, where the next update puts it
  add --parent ID TEXT     a subtask, under the task with the ID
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
	fail := func(err error) int {
		fmt.Fprintln(errs, "terminus todo:", err)
		return 1
	}
	l, err := openList(listFor(*name, cwd))
	if err != nil {
		return fail(err)
	}
	defer l.close()
	rest := flags.Args()
	if len(rest) == 0 {
		usage()
		return 2
	}
	switch cmd := rest[0]; {
	case cmd == "list" && len(rest) == 1:
		text, err := l.text()
		if err != nil {
			return fail(err)
		}
		fmt.Fprint(out, text)
		return 0
	case cmd == "add":
		f := flag.NewFlagSet("add", flag.ContinueOnError)
		f.SetOutput(errs)
		under := f.String("under", "", "the theme")
		parent := f.String("parent", "", "the ID of the task it is a subtask of")
		if f.Parse(rest[1:]) != nil || f.NArg() == 0 {
			usage()
			return 2
		}
		if *parent != "" {
			_, err = l.addSub(*parent, strings.Join(f.Args(), " "))
		} else {
			_, _, err = l.add(*under, strings.Join(f.Args(), " "))
		}
	case cmd == "edit" && len(rest) >= 3:
		err = l.edit(rest[1], strings.Join(rest[2:], " "))
	case cmd == "done" && len(rest) == 2:
		err = l.done(rest[1])
	default:
		usage()
		return 2
	}
	if err != nil {
		return fail(err)
	}
	return 0
}

// --- a list's database, for the command and the MCP server ----------------------------------

type listDB struct {
	cfg *Config
	s   *store
}

var errNoList = errors.New("there is no to-do list here")

func openList(cfg *Config) (*listDB, error) {
	if cfg == nil || cfg.Target == "" {
		return nil, errNoList
	}
	s, err := openStore(filepath.Join((&Compiler{Config: cfg}).dir(), "todo.db"))
	if err != nil {
		return nil, err
	}
	s.who = "terminus todo"
	return &listDB{cfg, s}, nil
}

func (l *listDB) close()                { l.s.close() }
func (l *listDB) text() (string, error) { return l.s.load() }

func (l *listDB) change(f func(text string) (string, error)) error {
	text, err := l.s.load()
	if err != nil {
		return err
	}
	if text, err = f(text); err != nil {
		return err
	}
	text, _ = withIDs(text, newID)
	return l.s.save(text)
}

// add puts a task under a theme (found by its name), else on top; it gives the task's ID, and
// whether it found the theme.
func (l *listDB) add(theme, task string) (string, bool, error) {
	task = strings.Join(strings.Fields(task), " ")
	if task == "" {
		return "", false, errors.New("the task has no text")
	}
	id, found := newID(), false
	err := l.change(func(text string) (string, error) {
		var changed string
		changed, found = addTo(text, theme, task+idTail(id))
		return changed, nil
	})
	return id, found, err
}

// addSub puts a subtask under a task, by its ID; it gives the subtask's ID.
func (l *listDB) addSub(parent, task string) (string, error) {
	task = strings.Join(strings.Fields(task), " ")
	if task == "" {
		return "", errors.New("the task has no text")
	}
	parent = strings.TrimPrefix(strings.TrimSpace(parent), "^")
	id := newID()
	err := l.change(func(text string) (string, error) {
		changed, ok := addUnder(text, parent, task+idTail(id))
		if !ok {
			return "", fmt.Errorf("no item has the ID %s", parent)
		}
		return changed, nil
	})
	return id, err
}

func (l *listDB) edit(id, text string) error {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return errors.New("no text")
	}
	return l.changeItem(id, func(mark, _ string) (string, string) { return mark, text })
}

// note gives an item new details, after " | ", keeping its title.
func (l *listDB) note(id, details string) error {
	details = strings.Join(strings.Fields(details), " ")
	return l.changeItem(id, func(mark, line string) (string, string) {
		title, _ := Split(line)
		if details == "" {
			return mark, title
		}
		return mark, title + " | " + details
	})
}

func (l *listDB) done(id string) error {
	return l.changeItem(id, func(_, line string) (string, string) { return "+", line })
}

func (l *listDB) changeItem(id string, f func(mark, text string) (string, string)) error {
	id = strings.TrimPrefix(strings.TrimSpace(id), "^")
	return l.change(func(text string) (string, error) {
		changed, ok := changeItem(text, id, f)
		if !ok {
			return "", fmt.Errorf("no item has the ID %s", id)
		}
		return changed, nil
	})
}

// item is the item with the ID, if the list has it.
func (l *listDB) item(id string) *Item {
	text, _ := l.text()
	return findItem(Parse(text), id)
}

type project struct{ Name, Folder, Todo string }

// projects are the projects of the app's windows, open and closed.
func projects() []*project {
	var st struct {
		Windows []struct {
			Project *project `json:"project"`
		} `json:"windows"`
		Closed []struct {
			Project *project `json:"project"`
		} `json:"closed"`
	}
	claude.ReadJSON(filepath.Join(claude.StateHome(), "claude-terminus", "state.json"), &st)
	var all []*project
	for _, w := range st.Windows {
		all = append(all, w.Project)
	}
	for _, w := range st.Closed {
		all = append(all, w.Project)
	}
	return slices.DeleteFunc(all, func(p *project) bool { return p == nil || p.Todo == "" })
}

// listFor is the list of the named project, else of the project whose folder cwd is in, else
// the app's.
func listFor(name, cwd string) *Config {
	c := LoadConfig()
	var best *project
	for _, p := range projects() {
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

// listOf is the list kept in target (a Config's Target), the app's or a project's.
func listOf(target string) *Config {
	c := LoadConfig()
	if c.Target == target {
		return c
	}
	for _, p := range projects() {
		if _, t := Files(p.Todo); t == target {
			return c.ForProject(p.Name, p.Folder, p.Todo)
		}
	}
	return nil
}

// addTo puts a task under a theme (found by its name), or on top of the list.
func addTo(text, theme, task string) (string, bool) {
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
			return strings.Join(out, "\n") + "\n", true
		}
	}
	return "- " + task + "\n\n" + text, false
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
