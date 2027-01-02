package server

import (
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"terminus/internal/claude"
)

// Build tells one build of the program from another.
func Build() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	st, err := os.Stat(exe)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d-%d", st.ModTime().UnixNano(), st.Size())
}

// code is a sum of what the server is made of (build.sh); "" in a program built without it.
var code string

// SameCode is whether the server of the client is no different from this program's: only the app
// has changed since. An older one doesn't say.
func (k *Client) SameCode() bool { return code != "" && k.code == code }

// Older is whether build a is of an earlier time than b.
func Older(a, b string) bool {
	when := func(build string) int64 {
		t, _, _ := strings.Cut(build, "-")
		n, _ := strconv.ParseInt(t, 10, 64)
		return n
	}
	return when(a) != 0 && when(a) < when(b)
}

// Run is the server as a program, until a signal or a newer server ends it. It gives the exit code.
func Run() int {
	// Started from a Claude Code session, its variables would change how ours behave.
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); k == "CLAUDECODE" || strings.HasPrefix(k, "CLAUDE_") {
			os.Unsetenv(k)
		}
	}
	l, err := ListenLocal(Socket())
	if err != nil {
		slog.Error("the server did not start", "error", err)
		return 1
	}
	s := New()
	s.quit = func() { l.Close() }
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-stop
		l.Close()
	}()
	claude.LentToken = s.main.lentLogin
	s.keepLimits = claude.SaveUsage
	s.readLimits()
	s.startWithApp()
	s.startVaults()
	go s.watchIcons()
	s.notices.keepIn(filepath.Join(claude.StateHome(), "terminus", "notices.json"))
	s.startLists()
	s.net.open()
	over, cleared := make(chan struct{}), make(chan struct{})
	go s.serveLists(2*time.Second, over)
	go s.watchNotices(over)
	go s.code.watch(over)
	go func() { s.showNotices(over); close(cleared) }()
	go s.Tidy(time.Minute, 10)
	renewed := make(chan bool, 1)
	go func() {
		if s.updated(Build, 20*time.Second, 3, over) {
			renewed <- true
			l.Close()
		}
	}()
	slog.Info("the server runs", "socket", Socket())
	if err := s.Serve(l); err != nil {
		slog.Error("the server stopped", "error", err)
	}
	close(over)
	s.Close()
	select { // the notifications go with it
	case <-cleared:
	case <-time.After(2 * time.Second):
	}
	select {
	case <-renewed:
		return again(s.withApp.is())
	default:
	}
	return 0
}

// updated waits until there is a new version of the server's program and no session has been in use
// for a while, that is times checks in a row. Meanwhile no check of a task starts by
// itself. Then the server takes nothing on any more. It is false if done is closed first.
func (s *Server) updated(build func() string, every time.Duration, times int, done <-chan struct{}) bool {
	tick := time.NewTicker(every)
	defer tick.Stop()
	last, idle, told := s.build, 0, false
	for {
		select {
		case <-tick.C:
		case <-done:
			return false
		}
		now := build()
		if now == "" || now == s.build || now != last { // none, or it is only being put there
			last, idle = now, 0
			if now == s.build {
				s.leaving.Store(false)
			}
			continue
		}
		s.leaving.Store(true)
		if !told {
			told = true
			slog.Info("there is a new version: the server starts again once no session works")
		}
		if s.inUse(true) {
			idle = 0
		} else if idle++; idle >= times && s.retire(true) == nil {
			return true
		}
	}
}

// again has the program in this one's place go on as the server, with the same process: whatever
// started that needn't know.
func again(withApp bool) int {
	if withApp {
		os.Setenv(envWithApp, "1")
	}
	exe, err := os.Executable()
	if err == nil {
		slog.Info("the server starts again, with the new version")
		err = syscall.Exec(exe, append([]string{exe}, os.Args[1:]...), os.Environ())
	}
	slog.Error("the new version did not start", "error", err)
	return 1
}

// How long Local waits for a server, and how often it has one started meanwhile.
var localWait, startEvery = 25 * time.Second, time.Second

// Local connects to this computer's server. If there is none, or an older one that is not in
// use, it has start start one. It asks for that again and again: while the one before still ends,
// systemd takes the service to be running, and does nothing.
func Local(build string, start func() error, onNews func(*Update, *Overview), onLost func()) (*Client, error) {
	started := false
	var asked time.Time
	var last error
	for end := time.Now().Add(localWait); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		c, err := net.Dial("unix", Socket())
		if err == nil {
			// Only the connection that is kept tells of its loss.
			kept := make(chan bool, 1)
			k, err := Connect(c, onNews, func() {
				if <-kept {
					onLost()
				}
			})
			if err != nil {
				kept <- false
				return nil, err
			}
			if k.Build == build || started {
				kept <- true
				return k, nil
			}
			if _, err := k.Call(Call{Do: "retire"}); err != nil { // it is in use: it will do
				kept <- true
				return k, nil
			}
			kept <- false
			k.Close()
			continue
		}
		last = err
		if time.Since(asked) >= startEvery {
			if err := start(); err != nil {
				if last = err; !started {
					return nil, err
				}
			}
			started, asked = true, time.Now()
		}
	}
	return nil, fmt.Errorf("The server did not start: %w", last)
}

// Running is whether this computer's server runs.
func Running() bool {
	c, err := net.Dial("unix", Socket())
	if err != nil {
		return false
	}
	c.Close()
	return true
}

var launched atomic.Bool // the one that Launch started still runs

// Launch starts a server for as long as the app runs, and a little longer: words are the program
// and its arguments, log is where its output goes. It does nothing while the last one still runs.
func Launch(words []string, log string) error {
	if !launched.CompareAndSwap(false, true) {
		return nil
	}
	cmd := exec.Command(words[0], words[1:]...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Dir = "/"
	cmd.Env = append(os.Environ(), envWithApp+"=1")
	if out, err := os.OpenFile(log, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		cmd.Stdout, cmd.Stderr = out, out
		defer out.Close()
	}
	if err := cmd.Start(); err != nil {
		launched.Store(false)
		return err
	}
	go func() { cmd.Wait(); launched.Store(false) }()
	return nil
}
