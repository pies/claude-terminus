// Package running finds the Claude Code sessions that run on this computer, whatever app they are
// in: Claude Code writes a file for each (sessions/PID.json in an account's folder), and the
// processes say the rest: what app it is, what it uses, and whether it is in an AWS vault.
package running

import (
	"cmp"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"terminus/internal/claude"
)

// The apps a session runs in, besides the names of terminals and editors.
const (
	Desktop       = "Terminus Desktop"
	Server        = "Terminus Server"
	ClaudeDesktop = "Claude Desktop"
	Terminal      = "Terminal"
	Background    = "Background Job"
	Nested        = "Another Session" // one that Claude started, in another one
)

// Session is a claude that runs.
type Session struct {
	Pid     int       `json:"pid"`
	ID      string    `json:"id"`
	Cwd     string    `json:"cwd"`
	Name    string    `json:"name,omitempty"` // as Claude Code calls it; may be empty
	Account string    `json:"account,omitempty"`
	Host    string    `json:"host"`             // the computer
	App     string    `json:"app"`              // one of the above
	In      string    `json:"in,omitempty"`     // more of it: the terminal's or the editor's name
	Status  string    `json:"status,omitempty"` // busy, idle, waiting…, as Claude Code says; may be empty
	Job     string    `json:"job,omitempty"`    // of a background job
	Since   time.Time `json:"since"`
	AWS     bool      `json:"aws,omitempty"`     // it has the credentials of an AWS vault
	Profile string    `json:"profile,omitempty"` // which, if known
	Memory  int64     `json:"memory"`            // bytes, with what it started
	CPU     float64   `json:"cpu"`               // percent of one core, with what it started; below 0: not known yet
	Others  int       `json:"others,omitempty"`  // processes that it started

	Processes []Process `json:"processes,omitempty"` // itself, and those: each before the ones it started

	Far string `json:"-"` // for the app: the other computer it runs on

	start string // of the process, to know it from a later one with its number
}

// Process is one of a session's.
type Process struct {
	Pid     int     `json:"pid"`
	Depth   int     `json:"depth,omitempty"` // 0 is claude itself
	Command string  `json:"command"`         // with its arguments
	Memory  int64   `json:"memory"`
	CPU     float64 `json:"cpu"` // as Session.CPU
}

// process is one of the system's.
type process struct {
	depth       int // below the session's
	pid, parent int
	name        string // of its program, without the folder
	start       string
	cpu         time.Duration
	resident    int64 // bytes; only on a Mac
}

// key names it, also once another process has its number.
func (p *process) key() string { return strconv.Itoa(p.pid) + " " + p.start }

// file is what Claude Code writes of a session that runs.
type file struct {
	Pid        int    `json:"pid"`
	SessionID  string `json:"sessionId"`
	Cwd        string `json:"cwd"`
	StartedAt  int64  `json:"startedAt"`
	ProcStart  string `json:"procStart"`
	Kind       string `json:"kind"`
	Entrypoint string `json:"entrypoint"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	JobID      string `json:"jobId"`
}

// Reader reads what runs, again and again: the CPU used is that since the time before.
type Reader struct {
	at       time.Time
	cpu      map[string]time.Duration // by process
	not      map[string]bool          // processes that are no sessions, not looked at again
	origins  map[string]origin        // of the detached ones, by process
	commands map[string]string        // by process and name: another program can take a process over
	Dir      string                   // for the tests: where the sessions' files are, instead of the accounts' folders
}

// settles: a process this old that has no session's file won't write one.
const settles = 2 * time.Minute

// Read lists the sessions, the oldest first. It takes some milliseconds.
func (r *Reader) Read() []*Session {
	all := processes()
	now := time.Now()
	byPid, children := map[int]*process{}, map[int][]*process{}
	for _, p := range all {
		byPid[p.pid] = p
		children[p.parent] = append(children[p.parent], p)
	}
	host, _ := os.Hostname()
	host, _, _ = strings.Cut(host, ".") // a Mac's is Name.local
	found := map[int]*Session{}
	files := map[int]*file{}
	accounts := append([]string{""}, claude.Accounts()...)
	if r.Dir != "" {
		accounts = accounts[:1]
	}
	not := map[string]bool{}
	for _, account := range accounts {
		dir := cmp.Or(r.Dir, filepath.Join(claude.ConfigDir(account), "sessions"))
		for _, p := range all {
			if r.not[p.key()] {
				not[p.key()] = true
				continue
			}
			// The files of thousands that are gone may be there: ask for those of what runs.
			var f file
			if found[p.pid] != nil || !claude.ReadJSON(filepath.Join(dir, strconv.Itoa(p.pid)+".json"), &f) || !f.of(p) {
				continue
			}
			env := environment(p.pid)
			s := &Session{Pid: p.pid, ID: f.SessionID, Account: account, Cwd: f.Cwd, Name: f.Name, Host: host, Status: f.Status, Job: f.JobID,
				Since: time.UnixMilli(f.StartedAt), start: p.start}
			if dir := env["CLAUDE_CONFIG_DIR"]; dir != "" { // accounts can share the folder of these files
				s.Account = accountOf(dir)
			}
			s.AWS, s.Profile = inVault(env)
			found[p.pid], files[p.pid] = s, &f
		}
	}
	for _, p := range all {
		if found[p.pid] == nil && p.settled() {
			not[p.key()] = true
		}
	}
	r.not = not
	r.detached(byPid, children, found)
	cpu, commands := map[string]time.Duration{}, map[string]string{}
	passed := now.Sub(r.at)
	var out []*Session
	for pid, s := range found {
		s.App, s.In = appOf(files[pid], byPid, found)
		var used time.Duration
		known := false
		for _, p := range family(byPid[pid], children, found) {
			key := p.key()
			cpu[key] = p.cpu
			before, ok := r.cpu[key]
			known = known || ok
			one := Process{Pid: p.pid, Depth: p.depth, Memory: memory(p), CPU: -1}
			if ok || r.cpu != nil && p.pid != pid && !p.settled() { // a new child: all it used is since then
				d := max(p.cpu-before, 0)
				used += d
				if passed > 0 {
					one.CPU = 100 * float64(d) / float64(passed)
				}
			}
			named := key + " " + p.name
			if one.Command, ok = r.commands[named]; !ok {
				one.Command = commandText(arguments(p.pid), p.name)
			}
			commands[named] = one.Command
			s.Memory += one.Memory
			s.Processes = append(s.Processes, one)
		}
		s.Others = len(s.Processes) - 1
		s.CPU = -1
		if known && passed > 0 {
			s.CPU = 100 * float64(used) / float64(passed)
		}
		out = append(out, s)
	}
	r.at, r.cpu, r.commands = now, cpu, commands
	slices.SortFunc(out, func(a, b *Session) int { return cmp.Or(a.Since.Compare(b.Since), a.Pid-b.Pid) })
	return out
}

// of is whether the file is that of this process, not of an earlier one with its number.
func (f *file) of(p *process) bool {
	return f.Pid == p.pid && f.SessionID != "" && (f.ProcStart == "" || !startKnown(f.ProcStart) || f.ProcStart == p.start)
}

func accountOf(dir string) string {
	for _, a := range claude.Accounts() {
		if filepath.Clean(dir) == claude.ConfigDir(a) {
			return a
		}
	}
	return ""
}

// inVault: aws-vault, and the app's own vault, say so in the environment.
func inVault(env map[string]string) (yes bool, profile string) {
	profile = env["AWS_VAULT"]
	return profile != "" || env["AWS_CONTAINER_CREDENTIALS_FULL_URI"] != "", profile
}

// family is a session's process and all that it started, each before its own, but not another
// session with what that started.
func family(p *process, children map[int][]*process, sessions map[int]*Session) (out []*process) {
	var add func(p *process, depth int)
	add = func(p *process, depth int) {
		p.depth = depth
		out = append(out, p)
		for _, c := range children[p.pid] {
			if sessions[c.pid] == nil && len(out) < 1000 && depth < 100 {
				add(c, depth+1)
			}
		}
	}
	add(p, 0)
	return out
}

// commandText is a command as it is shown: the program without its folder, then its arguments, on
// one line.
func commandText(args []string, name string) string {
	if len(args) == 0 || args[0] == "" {
		return name
	}
	args = slices.Clone(args)
	if program, rest, ok := strings.Cut(args[0], " "); ok { // some write all of it there
		args = append([]string{program, rest}, args[1:]...)
	}
	args[0] = filepath.Base(args[0])
	text := strings.Join(strings.Fields(strings.Join(args, " ")), " ")
	if r := []rune(text); len(r) > 500 {
		text = string(r[:500]) + "…"
	}
	return text
}

// hosts are the programs a session can run in, by the start of their process's name (Linux cuts it
// at 15 characters).
var hosts = []struct{ process, app, name string }{
	{"claude-desktop", ClaudeDesktop, ""}, {"Claude", ClaudeDesktop, ""},
	{"terminus-server", Server, ""},
	{"gnome-terminal", Terminal, "GNOME Terminal"}, {"ptyxis", Terminal, "Ptyxis"}, {"kgx", Terminal, "Console"},
	{"konsole", Terminal, "Konsole"}, {"kitty", Terminal, "kitty"}, {"alacritty", Terminal, "Alacritty"},
	{"ghostty", Terminal, "Ghostty"}, {"wezterm", Terminal, "WezTerm"}, {"foot", Terminal, "foot"},
	{"tilix", Terminal, "Tilix"}, {"terminator", Terminal, "Terminator"}, {"xfce4-terminal", Terminal, "Xfce Terminal"},
	{"xterm", Terminal, "XTerm"}, {"tmux", Terminal, "tmux"}, {"zellij", Terminal, "Zellij"}, {"screen", Terminal, "screen"},
	{"sshd", Terminal, "SSH"}, {"Terminal", Terminal, "Terminal"}, {"iTerm", Terminal, "iTerm"},
	{"code", Terminal, "VS Code"}, {"Code Helper", Terminal, "VS Code"}, {"Electron", Terminal, "VS Code"}, {"cursor", Terminal, "Cursor"},
	{"goland", Terminal, "GoLand"}, {"phpstorm", Terminal, "PhpStorm"}, {"webstorm", Terminal, "WebStorm"},
	{"pycharm", Terminal, "PyCharm"}, {"idea", Terminal, "IntelliJ IDEA"}, {"datagrip", Terminal, "DataGrip"},
	{"clion", Terminal, "CLion"}, {"rustrover", Terminal, "RustRover"}, {"rubymine", Terminal, "RubyMine"},
}

// appOf is the app a session runs in: the first known one among the processes that started it.
func appOf(f *file, all map[int]*process, sessions map[int]*Session) (app, in string) {
	if f.JobID != "" {
		return Background, ""
	}
	if f.Entrypoint == desktopEntry {
		return ClaudeDesktop, ""
	}
	p := all[f.Pid]
	for range 50 { // the numbers can't go round, but who knows
		if p = all[p.parent]; p == nil || p.pid <= 1 {
			break
		}
		if s := sessions[p.pid]; s != nil {
			return Nested, s.Name
		}
		if p.name == "terminus" || p.name == "claude-terminus" || p.pid == os.Getpid() || p.name == own() {
			if args := arguments(p.pid); len(args) > 1 && args[1] == "serve" {
				return Server, ""
			}
			return Desktop, ""
		}
		for _, h := range hosts {
			if strings.HasPrefix(p.name, h.process) {
				return h.app, h.name
			}
		}
	}
	if f.Entrypoint == "claude-vscode" {
		return Terminal, "VS Code"
	}
	return Terminal, ""
}

// desktopEntry is what Claude Code calls being started by Claude Desktop.
const desktopEntry = "claude-desktop"

// own is this program's name, as the system has it.
func own() string {
	name := filepath.Base(os.Args[0])
	return name[:min(len(name), nameMax)]
}

// ErrStays: it was told to stop, and runs on.
var ErrStays = errors.New("It did not stop")

// Stop ends it, and waits for that. Its conversation is kept. With force, it gets no time to
// tidy up.
func (s *Session) Stop(force bool) error {
	if !s.runs() {
		return nil
	}
	if s.Job != "" && !force {
		if h := claude.HeldBy(s.ID, s.Account); h != nil && h.JobID == s.Job {
			return h.StopJob()
		}
	}
	sig := syscall.SIGTERM
	if force {
		sig = syscall.SIGKILL
	}
	if err := syscall.Kill(s.Pid, sig); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	if !s.Ends() {
		return ErrStays
	}
	return nil
}

// Ends waits up to six seconds for it to end; false: it runs on.
func (s *Session) Ends() bool {
	for range 60 {
		if !s.runs() {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

// runs is whether its process is still there, and is not a later one with its number.
func (s *Session) runs() bool {
	p := find(s.Pid)
	return p != nil && p.start == s.start
}

// Same is whether both are one run of claude.
func (s *Session) Same(o *Session) bool { return s.Pid == o.Pid && s.start == o.start }

// Ours is whether it runs in this app or its server, not in another app.
func (s *Session) Ours() bool { return s.App == Desktop || s.App == Server }
