package server

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"terminus/internal/claude"
)

// Other computers. An app is paired with one server only, the main one: that one is paired with the
// servers of the others, and passes the app's connections on to them. So the app needs neither
// their addresses nor a pairing with each, and a phone that is removed from the main server has lost
// them all.
//
// To use a session of another computer, an app connects once more, and says in its hello where to
// (Call.To). After that the two talk as if there were nothing in between. Behind a computer there can
// be more: an app on a laptop talks to the laptop's own server, which leads to the main one, which
// leads to the rest.

type computers struct {
	mu    sync.Mutex
	all   []*Remote
	asked time.Time // what is behind them
	keys  *keyStore
	dir   string // its certificate's
}

const askAgain = 10 * time.Second

func computersFile() string {
	return filepath.Join(claude.StateHome(), "terminus", "computers.json")
}

func newComputers() *computers {
	c := &computers{keys: newKeyStore(), dir: networkDir()}
	claude.ReadJSON(computersFile(), &c.all)
	c.all = slices.DeleteFunc(c.all, func(r *Remote) bool { return r == nil })
	return c
}

// SavedComputers are those known when a server last ran, for an app that starts.
func SavedComputers() []Known {
	c := newComputers()
	return c.known(false)
}

// direct are those this server is paired with.
func (c *computers) direct() []Known {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.known(true)
}

// known lists them; direct: without those behind them. mu is held.
func (c *computers) known(direct bool) []Known {
	out := []Known{}
	seen := map[string]bool{ownID(): true}
	names := map[string]bool{}
	for _, r := range c.all {
		seen[r.Fingerprint], names[r.Name] = true, true
		out = append(out, Known{ID: r.Fingerprint, Name: r.Name, Way: []string{r.Fingerprint}, Use: r.Use})
	}
	if direct {
		return out
	}
	for _, r := range c.all {
		for _, b := range r.Behind {
			if seen[b.ID] {
				continue
			}
			seen[b.ID] = true
			if names[b.Name] || b.Name == hostName() {
				b.Name += " (" + r.Name + ")"
			}
			names[b.Name] = true
			b.Use = Use{}
			b.Way, b.Via = []string{r.Fingerprint, b.ID}, r.Name
			out = append(out, b)
		}
	}
	return out
}

// list also asks the computers, from time to time, what is behind them (and compares the shortcuts): the next list has it. Another
// device gets only the ones this server is paired with, so that two that know each other don't
// go on asking.
func (c *computers) list(device bool) []Known {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !device && time.Since(c.asked) > askAgain {
		c.asked = time.Now()
		for _, r := range c.all {
			go c.look(*c.asSelf(r))
		}
	}
	return c.known(device)
}

// look asks a computer what it leads to.
func (c *computers) look(r Remote) {
	k, err := r.Connect(func(*Update, *Overview) {}, func() {})
	if err != nil {
		return // what was known stays
	}
	defer k.Close()
	if r.Work {
		c.keys.compare(k)
	}
	answer, err := k.Call(Call{Do: "computers"})
	if err != nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, o := range c.all {
		if o.Fingerprint == r.Fingerprint && !slices.EqualFunc(o.Behind, answer.Computers, func(a, b Known) bool { return a.ID == b.ID && a.Name == b.Name }) {
			o.Behind = answer.Computers
			if err := c.save(); err != nil {
				slog.Error("the other computers were not saved", "error", err)
			}
		}
	}
}

func (c *computers) save() error { return writeJSON(computersFile(), c.all) }

// add pairs with the computer of a pairing link, in the place of an earlier pairing.
func (c *computers) add(link string, use Use) error {
	l, err := ParseLink(strings.TrimSpace(link))
	if err != nil {
		return err
	}
	if same(l.Fingerprint, ownID()) {
		return errors.New("This is the link of this computer itself: paste it on the other one, or make one there")
	}
	as, err := certificate(c.dir)
	if err != nil {
		return err
	}
	r, err := pairAs(l, hostName(), as)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	use.Trust = use.Trust && use.Work
	r.Use = use
	r.Name = c.freeName(orElse(r.Name, "Computer"), r.Fingerprint)
	c.all = slices.DeleteFunc(c.all, func(o *Remote) bool { return o.Fingerprint == r.Fingerprint })
	c.all = append(c.all, r)
	c.asked = time.Time{}
	slog.Info("paired with another computer", "name", r.Name)
	return c.save()
}

// setUse changes what a computer is for.
func (c *computers) setUse(id string, use Use) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, r := range c.all {
		if r.Fingerprint == id {
			use.Trust = use.Trust && use.Work
			r.Use = use
			slog.Info("what a computer is for was set", "name", r.Name, "work", r.Work, "trust", r.Trust, "login", r.Lends)
			return c.save()
		}
	}
	return errors.New("This server is not paired with that computer")
}

// onlyRuns is whether this is the key of a computer that only runs Claude for this server.
func (c *computers) onlyRuns(key string) bool {
	r := c.find(key)
	return key != "" && r != nil && !r.Work
}

func (c *computers) freeName(name, id string) string {
	taken := func(name string) bool {
		return name == hostName() || slices.ContainsFunc(c.all, func(o *Remote) bool { return o.Name == name && o.Fingerprint != id })
	}
	free := name
	for n := 2; taken(free); n++ {
		free = fmt.Sprintf("%s %d", name, n)
	}
	return free
}

// forget removes a computer, and has it forget us if it can be told.
func (c *computers) forget(id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	i := slices.IndexFunc(c.all, func(r *Remote) bool { return r.Fingerprint == id })
	if i < 0 {
		return errors.New("This server is not paired with that computer")
	}
	r := c.asSelf(c.all[i])
	c.all = slices.Delete(c.all, i, i+1)
	go func() {
		if k, err := r.Connect(func(*Update, *Overview) {}, func() {}); err == nil {
			k.Call(Call{Do: "leave"})
			k.Close()
		}
	}()
	return c.save()
}

func (c *computers) find(id string) *Remote {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, r := range c.all {
		if r.Fingerprint == id {
			return c.asSelf(r)
		}
	}
	return nil
}

// asSelf is a copy that shows this server's certificate when it connects.
func (c *computers) asSelf(r *Remote) *Remote {
	copied := *r
	as, err := certificate(c.dir)
	if err != nil {
		slog.Error("this server can't show who it is", "error", err)
	}
	copied.as = as
	return &copied
}

func hostName() string { return HostName() }

// HostName is what this computer is called on the others.
func HostName() string {
	name, _ := os.Hostname()
	name, _, _ = strings.Cut(name, ".")
	return deviceName(name) // as the others keep it: a long one is cut
}

// ownID is what other computers know this one by; "" before other devices could connect.
func ownID() string {
	if _, err := os.Stat(filepath.Join(networkDir(), "certificate.pem")); err != nil {
		return ""
	}
	c, err := certificate(networkDir())
	if err != nil {
		return ""
	}
	return fingerprint(c.Certificate[0])
}

// --- passing a connection on ------------------------------------------------------------

// ErrOldHub: it would show its own sessions instead.
var ErrOldHub = errors.New("The server in between is of an older version: update it")

// passOn connects the client to another computer, until either ends that. There, it is this server's
// device: it can do what any device can.
func (k *conn) passOn(hello *Call, in *bufio.Reader) {
	fail := func(err error) { k.answer(hello, Reply{}, err) }
	r := k.s.others.find(hello.To[0])
	if r == nil {
		fail(errors.New("The server is not paired with this computer any more"))
		return
	}
	c, err := r.dial()
	if err != nil {
		fail(err)
		return
	}
	defer c.Close()
	next := Call{ID: hello.ID, Do: "hello", Protocol: hello.Protocol, Auth: r.auth(), To: hello.To[1:]}
	data, err := json.Marshal(next)
	if err != nil {
		fail(err)
		return
	}
	c.SetDeadline(time.Now().Add(2 * answerTime)) // it may pass it on, too
	from := bufio.NewReaderSize(c, 64<<10)
	var reply Reply
	if _, err = c.Write(append(data, '\n')); err == nil {
		var line []byte
		if line, err = readLine(from, maxGreeting); err == nil {
			err = json.Unmarshal(line, &reply)
		}
	}
	switch {
	case err != nil:
		fail(fmt.Errorf("%s gave no answer: %w", r.Name, err))
		return
	case reply.Error != "":
		fail(fmt.Errorf("%s: %s", r.Name, reply.Error))
		return
	case reply.Hops != len(next.To):
		fail(ErrOldHub)
		return
	}
	c.SetDeadline(time.Time{})
	reply.Hops++
	if k.send(reply) != nil {
		return
	}
	k.c.SetWriteDeadline(time.Time{})
	go func() {
		io.Copy(c, in)
		c.Close()
	}()
	io.Copy(k.c, from)
	k.c.Close() // ends the copying above
}

// Through connects by way of the server on this computer.
func Through(way []string, onNews func(*Update, *Overview), onLost func()) (*Client, error) {
	c, err := net.Dial("unix", Socket())
	if err != nil {
		return nil, err
	}
	return kept(c, Call{To: way}, 4*answerTime, onNews, onLost)
}

// kept greets the server, and gives a connection that is checked. onLost is called only for one
// that was made.
func kept(c net.Conn, hello Call, most time.Duration, onNews func(*Update, *Overview), onLost func()) (*Client, error) {
	made := make(chan bool, 1)
	late := time.AfterFunc(most, func() { c.Close() })
	k, _, err := connect(c, hello, onNews, func() {
		if <-made {
			onLost()
		}
	})
	late.Stop()
	made <- err == nil
	if err != nil {
		return nil, err
	}
	go k.check(checkEvery, answerTime)
	return k, nil
}
