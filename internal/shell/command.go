package shell

import (
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

// Columns is the width that commands see.
const Columns = 120

// Command is a command that runs.
type Command struct {
	cmd *exec.Cmd
	tty *os.File

	mu     sync.Mutex
	screen Screen
	ended  bool
}

// Start runs a command in the user's login shell, with a terminal of its own, so that it can
// ask for a password or a code. changed is called, from a goroutine, as output comes, at most
// every 50 ms; ended once, last, with the exit code (-1: ended by a signal).
func Start(shell, command, dir string, env []string, changed func(), ended func(code int)) (*Command, error) {
	cmd := exec.Command(shell, "-lc", command)
	cmd.Dir = dir
	// Output is shown as text: no colours, and nothing that takes the whole screen. Pagers
	// would keep the output to themselves.
	cmd.Env = append(os.Environ(), "TERM=dumb", "NO_COLOR=1", "PAGER=cat", "GIT_PAGER=cat", "SYSTEMD_PAGER=cat")
	cmd.Env = append(cmd.Env, env...)
	tty, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 40, Cols: Columns})
	if err != nil {
		return nil, err
	}
	c := &Command{cmd: cmd, tty: tty}
	read := make(chan struct{})
	dirty := make(chan struct{}, 1)
	go func() {
		defer close(read)
		buf := make([]byte, 32*1024)
		for {
			n, err := tty.Read(buf)
			c.mu.Lock()
			c.screen.Write(buf[:n])
			c.mu.Unlock()
			select {
			case dirty <- struct{}{}:
			default:
			}
			if err != nil {
				return
			}
		}
	}()
	go func() {
		over := make(chan struct{})
		var tell sync.WaitGroup
		tell.Go(func() {
			for {
				select {
				case <-dirty:
					changed()
					time.Sleep(50 * time.Millisecond)
				case <-over:
					return
				}
			}
		})
		cmd.Wait()
		select { // the last output may still be on its way, or something in the background goes on
		case <-read:
		case <-time.After(200 * time.Millisecond):
		}
		c.mu.Lock()
		c.ended = true
		c.mu.Unlock()
		tty.Close()
		close(over)
		tell.Wait()
		ended(cmd.ProcessState.ExitCode())
	}()
	return c, nil
}

// Text is the output so far; with last > 0, only that many lines from its end.
func (c *Command) Text(last int) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.screen.Text(last)
}

// Hidden is whether the command reads without showing what is typed, as for a password.
func (c *Command) Hidden() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ended {
		return false
	}
	hidden := false
	if raw, err := c.tty.SyscallConn(); err == nil {
		raw.Control(func(fd uintptr) {
			if t, err := unix.IoctlGetTermios(int(fd), unix.TCGETS); err == nil {
				hidden = t.Lflag&unix.ECHO == 0 && t.Lflag&unix.ICANON != 0
			}
		})
	}
	return hidden
}

// Type sends what was typed, as it is.
func (c *Command) Type(text string) {
	go c.tty.Write([]byte(text)) // (a command that does not read must not block the window)
}

// Interrupt is Ctrl+C.
func (c *Command) Interrupt() { c.Type("\x03") }

// Hangup ends the command, as closing its terminal does.
func (c *Command) Hangup() {
	pid := c.cmd.Process.Pid
	syscall.Kill(-pid, syscall.SIGHUP)
	time.AfterFunc(2*time.Second, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if !c.ended {
			syscall.Kill(-pid, syscall.SIGKILL)
		}
	})
}
