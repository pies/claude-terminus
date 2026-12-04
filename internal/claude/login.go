package claude

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"syscall"
)

// Login is Claude Code logging in: it waits until that is done in the browser, or for a code
// that the page shows. The page is not opened, so that it can be in any browser or profile.
type Login struct {
	cmd   *exec.Cmd
	stdin io.WriteCloser
}

var loginURL = regexp.MustCompile(`https://\S+`)

// StartLogin logs an account in. onURL gets the page's address, onEnd the outcome; both are
// called from goroutines.
func StartLogin(account string, onURL func(string), onEnd func(error)) (*Login, error) {
	PrepareAccount(account)
	cmd := exec.Command(Shell(), "-lc", "exec env BROWSER=true claude auth login")
	cmd.Dir = Home
	cmd.Env = append(os.Environ(), AccountEnv(account)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	l := &Login{cmd: cmd}
	var err error
	if l.stdin, err = cmd.StdinPipe(); err != nil {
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
	last := ""
	var readers sync.WaitGroup
	readers.Go(func() {
		lines(stdout, func(line []byte) {
			if u := loginURL.Find(line); u != nil {
				onURL(string(u))
			}
		})
	})
	readers.Go(func() {
		lines(stderr, func(line []byte) {
			if s := strings.TrimSpace(string(line)); s != "" {
				last = s
			}
		})
	})
	go func() {
		readers.Wait()
		err := cmd.Wait()
		if err != nil && last != "" {
			err = errors.New(last)
		}
		onEnd(err)
	}()
	return l, nil
}

// Code sends the code that the page showed.
func (l *Login) Code(code string) { io.WriteString(l.stdin, strings.TrimSpace(code)+"\n") }

func (l *Login) Cancel() { syscall.Kill(-l.cmd.Process.Pid, syscall.SIGTERM) }
