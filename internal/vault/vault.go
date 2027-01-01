package vault

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
	"terminus/internal/tty"

	"terminus/internal/claude"
)

const (
	spare   = 10 * time.Minute // credentials are got again this long before they end
	quiet   = 90 * time.Second // an aws-vault that says nothing for this long is ended
	calm    = 30 * time.Second // after a failure, a request doesn't ask the user again this soon
	slowPin = 15 * time.Second // a code from the YubiKey may be too old after this
)

const wrongPass = "That was not the passphrase"

type State int

const (
	Idle   State = iota
	Busy         // aws-vault runs
	Touch        // it waits for the YubiKey
	Asking       // it waits for a passphrase or a code
	Locked       // the user has to do something first; Message says what went wrong
)

// Status is what to show.
type Status struct {
	State   State  `json:"state"`
	Message string `json:"message,omitempty"`
	Prompt  string `json:"prompt,omitempty"` // what aws-vault asks, while Asking
	Hidden  bool   `json:"hidden,omitempty"` // the answer isn't shown
	// Which question it is, for an answer that is on its way not to be asked for again.
	Question int64 `json:"question,omitempty"`
	Wanted   bool  `json:"wanted,omitempty"` // somebody needs credentials now
	Ready    bool  `json:"ready,omitempty"`  // there are credentials
	// When the session ends. Until then new credentials come without the user.
	Until time.Time `json:"until,omitzero"`
}

// Credentials are for a short time.
type Credentials struct {
	AccessKeyId, SecretAccessKey, SessionToken string
	Expiration                                 time.Time
}

func (c *Credentials) left() time.Duration {
	if c == nil {
		return 0
	}
	return time.Until(c.Expiration)
}

// Vault runs one aws-vault command for all sessions that use it.
type Vault struct {
	cmd     Command
	dir     string // for its log
	changed func() // called from any goroutine

	mu       sync.Mutex
	st       Status
	present  bool // the user is at the app
	creds    *Credentials
	pass     string // the passphrase, only here in memory
	run      *run
	failed   time.Time
	waits    bool          // what ran last left it to the user to come
	asked    bool          // the user was asked in vain: not again by itself, until they unlock it
	away     bool          // they dismissed it: it doesn't show either, until no session needs it
	finished chan struct{} // closed when what runs now has ended
}

type run struct {
	tty    *os.File
	proc   *os.Process
	output string
	typed  bool      // the passphrase was given
	asked  time.Time // since when it waits for an answer
	slow   bool      // the answer took long
	last   time.Time // of the last output
}

func newVault(c Command, dir string, changed func()) *Vault {
	return &Vault{cmd: c, dir: dir, changed: changed}
}

func (v *Vault) Status() Status {
	v.mu.Lock()
	defer v.mu.Unlock()
	st := v.st
	st.Ready = v.creds.left() > 0
	return st
}

// update changes it, then tells.
func (v *Vault) update(f func()) {
	v.mu.Lock()
	f()
	v.mu.Unlock()
	v.changed()
}

// --- for the user ----------------------------------------------------------------------

// Want gets credentials now if there are none, because a session that uses them was opened.
func (v *Vault) Want() {
	v.mu.Lock()
	need := v.creds.left() < spare
	if need && v.run == nil && v.st.State != Busy && !v.away {
		v.st.Wanted = true
	}
	v.mu.Unlock()
	if need {
		v.start(false, false)
	}
}

// Unlock asks for the touch (again).
func (v *Vault) Unlock() { v.back(); v.start(true, false) }

// Renew starts a new session although the one that is there still lasts.
func (v *Vault) Renew() { v.back(); v.start(true, true) }

func (v *Vault) back() {
	v.mu.Lock()
	v.away = false
	v.mu.Unlock()
}

// Dismiss stops asking until the user unlocks it.
func (v *Vault) Dismiss() {
	v.update(func() {
		v.asked, v.away = true, true
		v.stopAsking()
	})
}

// Drop stops asking because no session needs it any more. One that does later shows that again. It is
// false if there was nothing to stop.
func (v *Vault) Drop() bool {
	v.mu.Lock()
	any := v.st.Wanted || v.away
	v.away = false
	if any {
		v.stopAsking()
	}
	v.mu.Unlock()
	if any {
		v.changed()
	}
	return any
}

// stopAsking is called with mu held.
func (v *Vault) stopAsking() {
	v.st.Wanted = false
	if v.run != nil {
		v.run.end()
	} else if v.st.State == Locked {
		v.st.State = Idle
	}
}

// SetPresent says whether the user is at the app. What waited for them goes on when they are.
func (v *Vault) SetPresent(on bool) {
	v.mu.Lock()
	again := on && !v.present && v.st.State == Locked && v.st.Wanted && !v.asked
	v.present = on
	v.mu.Unlock()
	if again {
		v.start(false, false)
	}
}

// Answer is for what aws-vault asks.
func (v *Vault) Answer(text string) {
	v.update(func() {
		if v.run == nil || v.st.State != Asking {
			return
		}
		if v.st.Hidden {
			v.pass = text
		}
		v.run.slow = time.Since(v.run.asked) > slowPin
		v.run.answer(text)
		v.st.State, v.st.Prompt, v.st.Message = Busy, "", ""
	})
}

func (r *run) answer(text string) {
	r.typed, r.last = true, time.Now()
	go r.tty.Write([]byte(text + "\n"))
}

func (r *run) end() {
	if r.proc != nil {
		syscall.Kill(-r.proc.Pid, syscall.SIGTERM)
	}
}

// Stop is for the end of the app.
func (v *Vault) Stop() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.pass, v.creds, v.st.Wanted = "", nil, false
	if v.run != nil {
		v.run.end()
	}
}

// --- for the sessions ------------------------------------------------------------------

var errLocked = errors.New("AWS Vault is locked. The user has to unlock it in Terminus (a touch of the YubiKey); ask them, then try again")

var errUnused = errors.New("The session that started this program is closed, so Terminus doesn't ask for AWS access. Open the session again, or start the program in another one")

// has is what there is now, without asking for it.
func (v *Vault) has() *Credentials {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.creds
}

// Get waits for credentials, until the user has unlocked them.
func (v *Vault) Get(ctx context.Context) (*Credentials, error) {
	for tried := false; ; tried = true {
		v.mu.Lock()
		creds, left, since := v.creds, v.creds.left(), time.Since(v.failed)
		away := v.st.State == Locked && v.failed.IsZero() && !v.present
		tired := v.finished == nil && since < calm
		tired = tired || tried && v.asked && v.finished == nil
		told := v.st.Wanted || v.away
		if left <= 0 && !v.away {
			v.st.Wanted = true
		}
		v.mu.Unlock()
		if left > 0 {
			if left < spare && since > spare/4 {
				v.start(false, false)
			}
			return creds, nil
		}
		if !told {
			v.changed()
		}
		if tired {
			return nil, errLocked
		}
		var wait <-chan struct{}
		if away { // the user isn't there, and it goes on when they are
			soon := make(chan struct{})
			time.AfterFunc(300*time.Millisecond, func() { close(soon) })
			wait = soon
		} else {
			wait = v.start(false, false)
		}
		select {
		case <-wait:
		case <-ctx.Done():
			return nil, errLocked
		}
	}
}

// --- aws-vault -------------------------------------------------------------------------

// start runs aws-vault, unless it does already. What it returns is closed when that has ended.
// asked: the user wants it.
func (v *Vault) start(asked, renew bool) <-chan struct{} {
	v.mu.Lock()
	if v.finished != nil {
		defer v.mu.Unlock()
		return v.finished
	}
	done := make(chan struct{})
	v.finished = done
	v.mu.Unlock()
	go func() {
		retry := true
		for range 4 { // a wrong passphrase, a code that was too old
			if !retry {
				break
			}
			retry = v.attempt(asked, renew)
			renew = false
		}
		came := false
		v.update(func() {
			v.finished = nil
			if v.st.State == Busy { // it was wrong too often
				v.st.State = Locked
			}
			came = v.waits && v.present && v.st.Wanted // meanwhile
			v.waits = false
		})
		close(done)
		if came {
			v.start(false, false)
		}
	}()
	return done
}

func (v *Vault) attempt(asked, renew bool) (retry bool) {
	profiles := chain(readConfig(), v.cmd.Profile)
	left, owner := v.list(profiles)
	v.mu.Lock()
	alone, again := !v.present && !asked, v.asked && !asked
	v.mu.Unlock()
	if left <= 0 && again {
		v.update(func() {
			if v.st.Wanted {
				v.st.State = Locked
			}
		})
		return false
	}
	if left <= 0 && alone {
		// It would ask for the YubiKey, and give up before the user is back.
		v.update(func() {
			v.st.State, v.st.Message, v.failed, v.st.Until = Locked, "", time.Time{}, time.Time{}
			v.waits = true
		})
		return false
	}
	v.update(func() {
		v.st.State, v.st.Prompt = Busy, ""
		if v.st.Message != wrongPass { // which is asked for again
			v.st.Message = ""
		}
	})
	needed := left <= 0 || renew // else it got no further than AWS
	if renew {
		v.shell("clear", owner)
	}
	creds, r, err := v.export()
	if err == nil {
		left, _ = v.list(profiles)
	}
	v.update(func() {
		v.run = nil
		if err == nil {
			v.creds, v.failed, v.asked, v.away = creds, time.Time{}, false, false
			v.st = Status{Until: creds.Expiration}
			if left > 0 {
				v.st.Until = time.Now().Add(left)
			}
			return
		}
		what := explain(r.output, err)
		wrong, old := strings.Contains(r.output, "KeyUnwrap"), strings.Contains(r.output, "MultiFactorAuthentication") && r.slow
		if wrong {
			v.pass = ""
		}
		retry = (wrong || old) && v.present && v.st.Wanted
		v.st.State, v.st.Message, v.st.Prompt, v.failed = Locked, what, "", time.Now()
		if !v.st.Wanted && !asked {
			v.st.State = Idle // it was dismissed, or only got ahead of time
		} else if retry {
			v.st.State = Busy
		}
		if needed && !retry {
			v.asked = true
		}
	})
	return retry
}

// explain says in a few words why aws-vault failed.
func explain(output string, err error) string {
	switch low := strings.ToLower(output); {
	case strings.Contains(output, "KeyUnwrap"):
		return wrongPass
	case strings.Contains(low, "timed out") && strings.Contains(low, "ykman"), strings.Contains(low, "touch your") && strings.Contains(low, "ykman: exit status"):
		return "The YubiKey was not touched in time"
	case strings.Contains(low, "no yubikey"), strings.Contains(low, "failed to connect to yubikey"):
		return "There is no YubiKey"
	case strings.Contains(output, "MultiFactorAuthentication"):
		return "AWS did not take the YubiKey's code"
	}
	lines := strings.Split(strings.TrimSpace(output), "\n")
	last := strings.TrimSpace(lines[len(lines)-1])
	if last == "" {
		return "aws-vault: " + err.Error()
	}
	if r := []rune(last); len(r) > 300 {
		last = string(r[:150]) + " … " + string(r[len(r)-150:])
	}
	return last
}

func (v *Vault) line(words ...string) string {
	var out []string
	for _, e := range v.cmd.Env {
		name, value, _ := strings.Cut(e, "=")
		out = append(out, name+"="+claude.ShellQuote(value))
	}
	for _, w := range append([]string{v.cmd.Binary}, words...) {
		out = append(out, claude.ShellQuote(w))
	}
	return strings.Join(out, " ")
}

// Environ is what aws-vault is run with.
var Environ = os.Environ

func command(line string) *exec.Cmd {
	// In the login shell, which knows where aws-vault and its settings are.
	cmd := exec.Command(claude.Shell(), "-lc", line)
	cmd.Dir = claude.Home
	cmd.Env = slices.DeleteFunc(Environ(), func(e string) bool { // it refuses to run inside another one
		return strings.HasPrefix(e, "AWS_VAULT=") || strings.HasPrefix(e, "AWS_CONTAINER_")
	})
	cmd.WaitDelay = time.Second
	return cmd
}

// shell runs an aws-vault that asks nothing.
func (v *Vault) shell(words ...string) string {
	cmd := command(v.line(words...))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // no terminal to ask on
	timer := time.AfterFunc(15*time.Second, func() {
		if cmd.Process != nil {
			syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
	})
	defer timer.Stop()
	out, _ := cmd.Output()
	return string(out)
}

func (v *Vault) list(profiles []string) (time.Duration, string) {
	return cached(v.shell("list"), profiles)
}

// export gets credentials. aws-vault asks on a terminal of ours, the answer is in a pipe.
func (v *Vault) export() (*Credentials, *run, error) {
	r := &run{last: time.Now()}
	words := append([]string{"export", "--format=json"}, v.cmd.Flags...)
	cmd := command("exec env " + v.line(append(words, v.cmd.Profile)...))
	master, slave, err := pty.Open()
	if err != nil {
		return nil, r, err
	}
	defer master.Close()
	r.tty = master
	cmd.Stdin, cmd.Stderr = slave, slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	var out strings.Builder
	cmd.Stdout = &out
	err = cmd.Start()
	slave.Close()
	if err != nil {
		return nil, r, err
	}
	v.mu.Lock()
	r.proc = cmd.Process
	v.run = r
	v.mu.Unlock()
	over := make(chan struct{})
	defer close(over)
	read := make(chan struct{})
	go func() {
		defer close(read)
		buf := make([]byte, 4096)
		for {
			n, err := master.Read(buf)
			if n > 0 {
				v.said(r, string(buf[:n]))
			}
			if err != nil {
				return
			}
		}
	}()
	go func() {
		for {
			select {
			case <-over:
				return
			case <-time.After(5 * time.Second):
				v.mu.Lock()
				if v.st.State != Asking && time.Since(r.last) > quiet {
					r.end()
				}
				v.mu.Unlock()
			}
		}
	}()
	err = cmd.Wait()
	select { // what it said last
	case <-read:
	case <-time.After(300 * time.Millisecond):
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	v.log(r.output, err)
	if err != nil {
		return nil, r, err
	}
	c := &Credentials{}
	if err := json.Unmarshal([]byte(out.String()), c); err != nil || c.AccessKeyId == "" {
		return nil, r, errors.New("it gave no credentials")
	}
	if c.Expiration.IsZero() { // permanent ones
		c.Expiration = time.Now().Add(time.Hour)
	}
	return c, r, nil
}

// said is for what aws-vault writes on its terminal.
func (v *Vault) said(r *run, text string) {
	v.mu.Lock()
	r.output += strings.ReplaceAll(text, "\r", "")
	r.last = time.Now()
	all := r.output
	v.mu.Unlock()
	prompt := strings.TrimSpace(all[strings.LastIndex(all, "\n")+1:])
	if !strings.HasSuffix(prompt, ":") && !strings.HasSuffix(prompt, "?") {
		if strings.Contains(strings.ToLower(text), "touch your") {
			v.update(func() { v.st.State = Touch })
		}
		return
	}
	hidden := false
	for range 10 { // it prints the question before it hides the answer
		if hidden = hides(r.tty); hidden {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	v.update(func() {
		if hidden && v.pass != "" && !r.typed {
			r.answer(v.pass)
			v.st.State = Busy
			return
		}
		r.asked = time.Now()
		v.st.State, v.st.Prompt, v.st.Hidden, v.st.Question = Asking, prompt, hidden, time.Now().UnixNano()
	})
}

func hides(term *os.File) (hidden bool) {
	if raw, err := term.SyscallConn(); err == nil {
		raw.Control(func(fd uintptr) {
			if echo, _, ok := tty.Echoes(int(fd)); ok {
				hidden = !echo
			}
		})
	}
	return hidden
}

// log keeps what aws-vault said, to see why it didn't work. (Not the credentials.)
func (v *Vault) log(output string, err error) {
	path := filepath.Join(v.dir, "aws-vault.log")
	if st, e := os.Stat(path); e == nil && st.Size() > 200_000 {
		os.Rename(path, path+".old")
	}
	os.MkdirAll(v.dir, 0o700)
	f, e := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if e != nil {
		return
	}
	defer f.Close()
	result := "ok"
	if err != nil {
		result = err.Error()
	}
	fmt.Fprintf(f, "%s %s: %s\n%s\n", time.Now().Format("2006-01-02 15:04:05"), v.cmd.Profile, result, strings.TrimSpace(output))
}
