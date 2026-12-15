package claude

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Options say how to start Claude Code for a session.
type Options struct {
	SessionID string
	Resume    bool
	Cwd       string
	Model     string
	Mode      string   // permission mode to start in; "" the default
	Env       []string // added to ours
	Effort    string
	Dirs      []string // Claude can use these too
	// A new session that goes on from another one, after the message At or else its end.
	Fork, At string
	// MCP is an --mcp-config of the app's own (the Terminus MCP), whose tools it allows.
	MCP string
	// Allow: more tools it may use without asking (a hidden check's read-only tools).
	Allow []string
}

// keptModes can be asked for at the start. Bypass permissions needs a flag of its own.
var keptModes = map[string]bool{"acceptEdits": true, "plan": true, "auto": true, "dontAsk": true}

// KeptMode says whether a tab starts in this mode again after a restart.
func KeptMode(mode string) bool { return keptModes[mode] }

func (o Options) args() []string {
	id := "--session-id"
	if o.Resume {
		id = "--resume"
	}
	args := []string{"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
		"--include-partial-messages", "--permission-prompt-tool", "stdio", "--chrome", id, o.SessionID}
	if !o.Resume && o.Fork != "" {
		args = append(args, "--resume", o.Fork, "--fork-session")
		if o.At != "" {
			args = append(args, "--resume-session-at", o.At)
		}
	}
	if o.Model != "" {
		args = append(args, "--model", o.Model)
	}
	if o.Effort != "" {
		args = append(args, "--effort", o.Effort)
	}
	for _, d := range o.Dirs {
		args = append(args, "--add-dir="+d)
	}
	if KeptMode(o.Mode) {
		args = append(args, "--permission-mode", o.Mode)
	}
	allow := o.Allow
	if o.MCP != "" { // with "=": both options take several values
		args = append(args, "--mcp-config="+o.MCP)
		allow = append([]string{"mcp__terminus"}, allow...)
	}
	if len(allow) > 0 {
		args = append(args, "--allowedTools="+strings.Join(allow, ","))
	}
	return args
}

// Process is a running claude: one JSON message per line each way.
type Process struct {
	cmd    *exec.Cmd
	out    chan []byte
	closed sync.Once
	done   chan struct{}
}

// shellQuote quotes a word for sh.
func ShellQuote(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789@%+=:,./_-") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}

// Shell is the user's shell.
func Shell() string {
	if sh := os.Getenv("SHELL"); sh != "" {
		return sh
	}
	if runtime.GOOS == "darwin" {
		return "/bin/zsh"
	}
	return "/bin/bash"
}

// Start runs claude through the user's login shell, which sets its environment up as in a
// terminal. onMessage and onExit are called from goroutines, one at a time, onExit last.
func Start(o Options, onMessage func(*Message), onExit func(code int, stderr string)) (*Process, error) {
	words := []string{"exec", "claude"}
	for _, a := range o.args() {
		words = append(words, ShellQuote(a))
	}
	cmd := exec.Command(Shell(), "-lc", strings.Join(words, " "))
	cmd.Dir = o.Cwd
	cmd.Env = append(append(os.Environ(), "CLAUDE_CODE_ENABLE_SDK_FILE_CHECKPOINTING=1"), o.Env...) // for /rewind
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}                                            // a group of its own, to stop all of it
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &Process{cmd: cmd, out: make(chan []byte, 256), done: make(chan struct{})}

	go func() { // writes in order, without making the caller wait
		defer stdin.Close()
		for {
			select {
			case line := <-p.out:
				if _, err := stdin.Write(line); err != nil {
					return
				}
			case <-p.done:
				return
			}
		}
	}()
	var mu sync.Mutex
	var tail []string
	keep := func(line string) {
		mu.Lock()
		tail = append(tail, line)
		tail = tail[max(0, len(tail)-20):]
		mu.Unlock()
	}
	var readers sync.WaitGroup
	readers.Go(func() {
		lines(stderr, func(line []byte) { keep(string(line)) })
	})
	readers.Go(func() {
		lines(stdout, func(line []byte) {
			if len(line) == 0 {
				return
			}
			var m Message
			if decode(line, &m) != nil || m.Type == "" {
				keep(string(line))
				return
			}
			onMessage(&m)
		})
	})
	go func() {
		readers.Wait()
		err := cmd.Wait()
		p.closed.Do(func() { close(p.done) })
		code := 0
		if err != nil {
			code = cmd.ProcessState.ExitCode()
		}
		onExit(code, strings.Join(tail, "\n"))
	}()
	return p, nil
}

// lines calls f with each line, however long.
func lines(r io.Reader, f func([]byte)) {
	br := bufio.NewReaderSize(r, 64*1024)
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			f([]byte(strings.TrimRight(string(line), "\r\n")))
		}
		if err != nil {
			return
		}
	}
}

func (p *Process) Pid() int { return p.cmd.Process.Pid }

// Send writes one message.
func (p *Process) Send(v any) {
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	select {
	case p.out <- append(data, '\n'):
	case <-p.done:
	}
}

// Stop ends claude and what it started in the foreground.
func (p *Process) Stop() {
	pid := p.Pid()
	syscall.Kill(-pid, syscall.SIGTERM)
	go func() {
		select {
		case <-p.done:
		case <-time.After(5 * time.Second):
			syscall.Kill(-pid, syscall.SIGKILL)
		}
	}()
}

// Wait is for the end of the process, at most this long.
func (p *Process) Wait(d time.Duration) {
	select {
	case <-p.done:
	case <-time.After(d):
	}
}
