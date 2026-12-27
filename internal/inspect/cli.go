package inspect

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

const usage = `terminus debug [command]: what the running app uses memory and CPU for

  status         memory, CPU, freezes of the window, and the tabs with their size (the default)
  cpu [seconds]  where the time goes in the next seconds (10): switch tabs, type or scroll meanwhile
  heap           what Go keeps in memory, by where it was made
  widgets        the GTK objects that Go keeps (the app started with GOTK4_DEBUG=profile-objects)
  stacks         what all goroutines do now
  gtk [times]    what the window's thread does now, in GTK too, a few times (3); needs gdb.
                 The window stands still for a second or two each time.

Freezes and the memory of each hour are also in the log, ~/.local/state/claude-terminus/reports/log.
`

// CLI asks the app that runs, and prints its answer.
func CLI(args []string, socket string, out, errOut io.Writer) int {
	args = append(args, "", "")
	command, count := args[0], 0
	if args[1] != "" {
		n, err := strconv.Atoi(args[1])
		if err != nil || n < 1 {
			fmt.Fprint(errOut, usage)
			return 2
		}
		count = n
	}
	fail := func(err error) int {
		fmt.Fprintln(errOut, "terminus debug:", err)
		return 1
	}
	switch command {
	case "", "status":
		command = "status"
	case "cpu":
		if count == 0 {
			count = 10
		}
		fmt.Fprintf(errOut, "Watching for %d seconds…\n", count)
	case "heap", "widgets", "stacks":
	case "gtk":
		if count == 0 {
			count = 3
		}
		if err := inC(socket, count, out); err != nil {
			return fail(err)
		}
		return 0
	case "help", "-h", "--help":
		fmt.Fprint(out, usage)
		return 0
	default:
		fmt.Fprint(errOut, usage)
		return 2
	}
	c, err := ask(socket, fmt.Sprintln(command, count))
	if err != nil {
		return fail(err)
	}
	defer c.Close()
	data, err := io.ReadAll(c)
	text := string(data)
	if err != nil {
		return fail(err)
	}
	if e, ok := strings.CutPrefix(text, "error: "); ok {
		return fail(fmt.Errorf("%s", strings.TrimSpace(e)))
	}
	if command == "status" || command == "stacks" {
		fmt.Fprint(out, text)
		return 0
	}
	path, more, _ := strings.Cut(strings.TrimSpace(text), "\n")
	if more != "" {
		fmt.Fprintf(out, "CPU: %s\n\n", more)
	}
	top := exec.Command("go", "tool", "pprof", "-symbolize=none", "-top", "-cum", "-nodecount=40", path)
	if command != "cpu" {
		top = exec.Command("go", "tool", "pprof", "-symbolize=none", "-top", "-nodecount=30", path)
	}
	top.Stdout, top.Stderr = out, errOut
	if err := top.Run(); err != nil {
		fmt.Fprintln(errOut, "No summary without Go:", err)
	}
	fmt.Fprintln(out, "\nMore: go tool pprof -http=:", path)
	return 0
}

func ask(socket, line string) (net.Conn, error) {
	c, err := net.Dial("unix", socket)
	if err != nil {
		return nil, fmt.Errorf("Claude Terminus does not run, or is older than this command (%w)", err)
	}
	_, err = io.WriteString(c, line)
	return c, err
}

var frame = regexp.MustCompile(`(?m)^#\d+ +(?:0x[0-9a-f]+ in )?(.+?) \(.*?(?: at (?:.*/)?(\S+))?$`)

// frames are the functions of gdb's stack, the innermost first, up to the main loop.
func frames(text string) (out []string) {
	for _, m := range frame.FindAllStringSubmatch(text, -1) {
		if m[1] == "???" {
			m[1] = "?" // no name: a function that the library doesn't export
		}
		out = append(out, strings.TrimSpace(fmt.Sprintf("%-50s %s", m[1], m[2])))
		if m[1] == "g_application_run" {
			break
		}
	}
	return out
}

// inC shows the window's thread with GTK's functions.
func inC(socket string, count int, out io.Writer) error {
	c, err := ask(socket, "trace\n")
	if err != nil {
		return err
	}
	defer c.Close()
	line, err := bufio.NewReader(c).ReadString('\n')
	if err != nil {
		return err
	}
	pid, ok := strings.CutPrefix(strings.TrimSpace(line), "pid ")
	if !ok {
		return fmt.Errorf("%s", strings.TrimPrefix(strings.TrimSpace(line), "error: "))
	}
	for i := range count {
		args := cStacks(pid)
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Env = append(os.Environ(), "LC_ALL=C")
		data, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("%s: %w\n%s", args[0], err, data)
		}
		text := string(data)
		if args[0] == "gdb" {
			f := frames(text)
			if len(f) == 0 {
				return fmt.Errorf("gdb showed no stack:\n%s", text)
			}
			text = strings.Join(f, "\n")
		}
		fmt.Fprintf(out, "--- %d of %d\n%s\n\n", i+1, count, text)
	}
	return nil
}
