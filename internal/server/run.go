package server

import (
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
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
	s.startVaults()
	go s.watchIcons()
	s.startLists()
	s.net.open()
	over := make(chan struct{})
	defer close(over)
	go s.serveLists(2*time.Second, over)
	go s.Tidy(time.Minute, 10)
	slog.Info("the server runs", "socket", Socket())
	if err := s.Serve(l); err != nil {
		slog.Error("the server stopped", "error", err)
	}
	s.Close()
	return 0
}

// Local connects to this computer's server. If there is none, or an older one that is not in
// use, it has start start one.
func Local(build string, start func() error, onNews func(*Update, *Overview), onLost func()) (*Client, error) {
	started := false
	var last error
	for end := time.Now().Add(8 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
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
		if !started {
			if last = start(); last != nil {
				return nil, last
			}
			started = true
		}
	}
	return nil, fmt.Errorf("The server did not start: %w", last)
}

// Launch starts the server so that it goes on without the app: words are the program and
// its arguments, log is where its output goes.
func Launch(words []string, log string) error {
	cmd := exec.Command(words[0], words[1:]...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Dir = "/"
	if out, err := os.OpenFile(log, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		cmd.Stdout, cmd.Stderr = out, out
		defer out.Close()
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
