package server

import (
	"bufio"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// A server joins a main one that it found (discover.go): it asks to be added there, and the user
// allows it on the main server. That gives the main server the use of this computer, and this one
// the main server's to-do list and AWS access if it is for work (Remote.Work). So both must be sure who the other is.
//
// Each has a key pair. They exchange the public keys with TLS, where each proves that it has the
// private one, and keep the other's: from then on no connection between them works without those
// keys. That the keys are those of the two computers that the user means, only the user can say: each
// computer has a short code, made of both keys and of a random number from each, and the user types
// the code of each on the other one. Somebody in between has another key, so the codes would be
// others; and a click alone allows nothing.
//
//	joining: its name and the hash of its random number →
//	                              ← main: its random number
//	joining: its random number →            (now both know the codes; the joining one shows its own)
//	                              ← main: allowed (that code was typed there; it shows its own)
//	joining: a pairing link →               (which was typed here)
//	                              ← main: added
//
// The hash comes first so that nobody can choose a number that makes a code they want. The link
// comes last, as who has it can use this computer: "allowed" can come from anybody.

const (
	joinTime = 5 * time.Minute // for the user to answer
	maxJoins = 3               // at a time
	maxTries = 3               // to type a code
)

// joinLine is one line between the two.
type joinLine struct {
	Name    string `json:"name,omitempty"`
	Commit  string `json:"commit,omitempty"`
	Nonce   string `json:"nonce,omitempty"`
	Allowed bool   `json:"allowed,omitempty"`
	Link    string `json:"link,omitempty"`
	Added   bool   `json:"added,omitempty"`
}

// joinCodes are what the two show, six digits each: the joining one's, and the main one's. The keys
// are the fingerprints of their certificates.
func joinCodes(joiningKey, mainKey, joiningNonce, mainNonce string) (joining, main string) {
	code := func(of string) string {
		h := sha256.New()
		for _, s := range []string{"terminus join", of, joiningKey, mainKey, joiningNonce, mainNonce} {
			binary.Write(h, binary.BigEndian, uint32(len(s)))
			h.Write([]byte(s))
		}
		n := binary.BigEndian.Uint64(h.Sum(nil)) % 1_000_000
		return fmt.Sprintf("%03d %03d", n/1000, n%1000)
	}
	return code("joining"), code("main")
}

// typed is whether the user typed this code.
func typed(text, code string) bool {
	digits := func(s string) string {
		return strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, s)
	}
	return code != "" && same(digits(text), digits(code))
}

var errCode = errors.New("That is not the code. Look at the other computer again")

// WrongCode is whether a call failed only because of the code: the user can try again.
func WrongCode(err error) bool { return err != nil && err.Error() == errCode.Error() }

func itoa(n int) string { return strconv.Itoa(n) }

// --- the main server's side ----------------------------------------------------------------

// Join is a computer that wants to join. It doesn't have the code: the user has to look there.
type Join struct {
	ID   string `json:"id"` // of the request
	Name string `json:"name"`
	Addr string `json:"addr"`
}

type joins struct {
	mu     sync.Mutex
	all    []*joinAsk
	refuse map[string]time.Time // addresses that the user said no to, until then
}

type joinAsk struct {
	Join
	code, own string // what the user is to type here, and what this one shows then
	tries     int
	answer    chan bool
	work      bool // what the user wants it for: Remote.Work
}

func (j *joins) list() []Join {
	j.mu.Lock()
	defer j.mu.Unlock()
	out := []Join{}
	for _, a := range j.all {
		if a.code != "" {
			out = append(out, a.Join)
		}
	}
	return out
}

func (j *joins) enter(name, addr string) (*joinAsk, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if time.Now().Before(j.refuse[addr]) {
		return nil, errors.New("It was not allowed there. Try again in a few minutes")
	}
	if len(j.all) >= maxJoins || slices.ContainsFunc(j.all, func(a *joinAsk) bool { return a.Addr == addr }) {
		return nil, errors.New("Others wait to be allowed there. Try again in a few minutes")
	}
	a := &joinAsk{Join: Join{ID: secret(9), Name: name, Addr: addr}, answer: make(chan bool, 1)}
	j.all = append(j.all, a)
	return a, nil
}

func (j *joins) leave(a *joinAsk) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.all = slices.DeleteFunc(j.all, func(o *joinAsk) bool { return o == a })
}

// decide is the user's answer: the code that the other computer shows, or no. It gives the code to
// type there.
func (j *joins) decide(id, code string, allow, work bool) (own string, err error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, a := range j.all {
		if a.ID != id || a.code == "" {
			continue
		}
		if allow && !typed(code, a.code) {
			if a.tries++; a.tries < maxTries {
				return "", errCode
			}
			allow, err = false, errors.New("That was not the code, three times. Nothing was connected")
		}
		if !allow {
			if j.refuse == nil {
				j.refuse = map[string]time.Time{}
			}
			j.refuse[a.Addr] = time.Now().Add(joinTime)
		}
		a.work = work
		select {
		case a.answer <- allow:
			if allow {
				own = a.own
			}
			return own, err
		default:
		}
	}
	return "", errors.New("That computer doesn't wait any more. Have it ask again")
}

// joined talks to a computer that wants to join, until it was added or not.
func (k *conn) joined(first *Call, in *bufio.Reader) {
	s := k.s
	if err := s.takeJoin(k, first, in); err != nil {
		k.answer(first, Reply{}, err)
	}
}

func (s *Server) takeJoin(k *conn, first *Call, in *bufio.Reader) error {
	key := peerKey(k.c)
	if key == "" || first.Join == nil || first.Join.Commit == "" {
		return errors.New("It didn't say who it is")
	}
	if name, _ := s.main.any(); name != "" {
		return fmt.Errorf("It is no main server any more: connect to %s", name)
	}
	who := *first.Join
	s.net.mu.Lock()
	var own string
	if s.net.cert != nil {
		own = fingerprint(s.net.cert.Certificate[0])
	}
	s.net.mu.Unlock()
	addr, _, _ := net.SplitHostPort(k.c.RemoteAddr().String())
	a, err := s.joins.enter(deviceName(who.Name), addr)
	if err != nil {
		return err
	}
	defer s.joins.leave(a)

	k.c.SetReadDeadline(time.Now().Add(greetTime))
	nonce := secret(16)
	if err := k.send(Reply{ID: first.ID, Join: &joinLine{Nonce: nonce}}); err != nil {
		return err
	}
	next, err := readJoin(in)
	if err != nil {
		return err
	}
	if !same(hashOf(next.Nonce), who.Commit) {
		return errors.New("Its numbers don't fit")
	}
	code, back := joinCodes(key, own, next.Nonce, nonce)
	s.joins.mu.Lock()
	a.code, a.own = code, back
	s.joins.mu.Unlock()
	slog.Info("a computer wants to join", "name", a.Name, "from", addr)
	notice := "join/" + a.ID
	s.notices.set(notice, &Notice{Kind: "join", Title: a.Name + " wants to join", Urgent: true, Request: a.ID, Body: a.Text()})
	defer s.notices.set(notice, nil)

	// The next line comes only after the answer. One that comes before, or the end of the
	// connection, ends it: the user there gave up.
	k.c.SetReadDeadline(time.Now().Add(2 * joinTime))
	type got struct {
		line *joinLine
		err  error
	}
	lines := make(chan got, 1)
	go func() {
		line, err := readJoin(in)
		lines <- got{line, err}
	}()
	select {
	case <-lines:
		return errors.New("It gave up")
	case <-time.After(joinTime):
		return errors.New("Nobody allowed it there in time")
	case ok := <-a.answer:
		s.notices.set(notice, nil)
		if !ok {
			return errors.New("It was not allowed there")
		}
	}
	if err := k.send(Reply{ID: first.ID, Join: &joinLine{Allowed: true}}); err != nil {
		return err
	}
	g := <-lines
	if g.err != nil {
		return g.err
	}
	l, err := ParseLink(g.line.Link)
	if err != nil {
		return err
	}
	if !same(l.Fingerprint, key) { // the codes were for another one
		return errors.New("Its link is of another computer")
	}
	if err := s.others.add(g.line.Link, a.work); err != nil {
		return err
	}
	return k.send(Reply{ID: first.ID, Join: &joinLine{Added: true}})
}

// Text says what it is about.
func (a Join) Text() string {
	return "It is at " + a.Addr + ". To allow it, type the code that it shows. " +
		"You can then use its sessions from here."
}

func readJoin(in *bufio.Reader) (*joinLine, error) {
	line, err := readLine(in, maxGreeting)
	if err != nil {
		return nil, err
	}
	var c Call
	if err := json.Unmarshal(line, &c); err != nil {
		return nil, err
	}
	if c.Join == nil {
		return nil, errors.New("It said nothing")
	}
	return c.Join, nil
}

// --- the side of the one that joins ---------------------------------------------------------

// joining is a request of this server, to another one.
type joining struct {
	name  string
	code  string // that the main server shows, for the user to type here
	tries int
	c     net.Conn
	in    *bufio.Reader

	over chan struct{} // closed once there is an answer
	err  error
}

func (s *Server) canJoin() error {
	if name, _ := s.main.any(); name != "" {
		return fmt.Errorf("%s is the main server already", name)
	}
	if len(s.others.direct()) > 0 {
		return errors.New("This is a main server itself: other computers were added to it")
	}
	return nil
}

// join asks a server that was found to add this one. It gives the code to type there.
func (s *Server) join(id string) (string, error) {
	if err := s.canJoin(); err != nil {
		return "", err
	}
	s.unjoin()
	s.net.mu.Lock()
	i := slices.IndexFunc(s.net.found, func(f Found) bool { return f.ID == id })
	if i < 0 {
		s.net.mu.Unlock()
		return "", errors.New("That server is not known. Look for it again")
	}
	to := s.net.found[i]
	s.net.mu.Unlock()
	cert, err := certificate(s.net.dir)
	if err != nil {
		return "", err
	}
	own := fingerprint(cert.Certificate[0])
	c, err := (&Remote{Name: to.Name, Addrs: []string{to.addr}, Fingerprint: to.ID, as: cert}).dial()
	if err != nil {
		return "", err
	}
	j := &joining{name: to.Name, c: c, in: bufio.NewReaderSize(c, 4<<10), over: make(chan struct{})}
	nonce := secret(16)
	c.SetDeadline(time.Now().Add(greetTime))
	code, err := func() (string, error) {
		if err := j.say(Call{Do: "join", Protocol: Protocol, Join: &joinLine{Name: hostName(), Commit: hashOf(nonce)}}); err != nil {
			return "", err
		}
		r, err := j.hear()
		if err != nil {
			return "", err
		}
		if r.Nonce == "" {
			return "", errors.New("It gave no answer")
		}
		if err := j.say(Call{Do: "join", Join: &joinLine{Nonce: nonce}}); err != nil {
			return "", err
		}
		code, back := joinCodes(own, to.ID, nonce, r.Nonce)
		j.code = back
		return code, nil
	}()
	if err != nil {
		c.Close()
		return "", fmt.Errorf("%s: %w", to.Name, err)
	}
	c.SetDeadline(time.Now().Add(joinTime + greetTime))
	s.joinMu.Lock()
	was := s.joining
	s.joining = j
	s.joinMu.Unlock()
	if was != nil { // another app asked at the same time
		was.c.Close()
	}
	go func() {
		r, err := j.hear()
		if err == nil && !r.Allowed {
			err = errors.New("It gave no answer")
		}
		if err != nil {
			j.err = fmt.Errorf("%s: %w", j.name, err)
			c.Close()
		} else {
			c.SetDeadline(time.Now().Add(joinTime)) // for the user here
		}
		close(j.over)
	}()
	return code, nil
}

func (j *joining) say(c Call) error {
	data, err := json.Marshal(c)
	if err == nil {
		_, err = j.c.Write(append(data, '\n'))
	}
	return err
}

func (j *joining) hear() (*joinLine, error) {
	line, err := readLine(j.in, maxGreeting)
	if err != nil {
		return nil, errors.New("The connection ended")
	}
	var r Reply
	if err := json.Unmarshal(line, &r); err != nil {
		return nil, err
	}
	if r.Error != "" {
		return nil, errors.New(deviceNote(r.Error))
	}
	if r.Join == nil {
		return nil, errors.New("It gave no answer")
	}
	return r.Join, nil
}

// joinWait waits until the request was allowed there.
func (s *Server) joinWait() error {
	s.joinMu.Lock()
	j := s.joining
	s.joinMu.Unlock()
	if j == nil {
		return errNoJoin
	}
	<-j.over
	return j.err
}

var errNoJoin = errors.New("This computer doesn't ask to join any more")

// joinDone: the user typed the code that the main server shows. Only now that one gets what it needs
// to connect.
func (s *Server) joinDone(code string) error {
	s.joinMu.Lock()
	j := s.joining
	if j == nil {
		s.joinMu.Unlock()
		return errNoJoin
	}
	select {
	case <-j.over:
	default:
		s.joinMu.Unlock()
		return errors.New("It was not allowed there yet")
	}
	wrong := j.err == nil && !typed(code, j.code)
	if wrong {
		if j.tries++; j.tries < maxTries {
			s.joinMu.Unlock()
			return errCode
		}
	}
	s.joining = nil
	s.joinMu.Unlock()
	defer j.c.Close()
	if j.err != nil {
		return j.err
	}
	if wrong {
		return errors.New("That was not the code, three times. Nothing was connected")
	}
	if err := s.canJoin(); err != nil {
		return err
	}
	link, err := s.net.linkSoon()
	if err != nil {
		return err
	}
	j.c.SetDeadline(time.Now().Add(3 * greetTime))
	if err := j.say(Call{Do: "join", Join: &joinLine{Link: link}}); err != nil {
		return err
	}
	r, err := j.hear()
	if err != nil {
		return fmt.Errorf("%s: %w. If a firewall runs here, it has to let port %d in", j.name, err, s.net.state().Port)
	}
	if !r.Added {
		return errors.New("It gave no answer")
	}
	slog.Info("this server joined a main one", "name", j.name)
	return s.net.stayOwn(false)
}

// unjoin takes the request back.
func (s *Server) unjoin() {
	s.joinMu.Lock()
	defer s.joinMu.Unlock()
	if s.joining != nil {
		s.joining.c.Close()
		s.joining = nil
	}
}

// linkSoon turns the network on, if it isn't, and makes a pairing link.
func (n *network) linkSoon() (string, error) {
	if !n.state().On {
		if err := n.turn(true); err != nil {
			return "", err
		}
	}
	for end := time.Now().Add(12 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		link, err := n.link()
		if err == nil || time.Now().After(end) {
			return link, err
		}
	}
}

// stayOwn keeps that the user wants no main server for this one: they aren't asked again.
func (n *network) stayOwn(own bool) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.set.Own == own {
		return nil
	}
	n.set.Own = own
	return n.save()
}

// deviceNote is what another computer says, as it can be shown: it can be anybody's.
func deviceNote(text string) string {
	if r := []rune(text); len(r) > 200 {
		text = string(r[:200])
	}
	return text
}
