package server

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"time"

	"claude-terminus/internal/claude"
)

// Link is what a new device needs to pair: it is shown as a QR code.
type Link struct {
	Addrs             []string
	Fingerprint, Code string
	Name              string // the computer's
}

func (l Link) String() string {
	q := url.Values{"a": l.Addrs, "f": {l.Fingerprint}, "c": {l.Code}, "n": {l.Name}}
	return "terminus://pair?" + q.Encode()
}

func ParseLink(s string) (l Link, err error) {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "terminus" || u.Host != "pair" {
		return l, errors.New("This is not a pairing link")
	}
	q := u.Query()
	l = Link{Addrs: q["a"], Fingerprint: q.Get("f"), Code: q.Get("c"), Name: q.Get("n")}
	if len(l.Addrs) == 0 || l.Fingerprint == "" || l.Code == "" {
		return l, errors.New("This pairing link is not complete")
	}
	return l, nil
}

// Paired is what a device gets when it is paired, and says from then on.
type Paired struct {
	Device string `json:"device"`
	Token  string `json:"token"`
}

// Remote is a server on another computer that this device was paired with.
type Remote struct {
	Name        string   `json:"name"`
	Addrs       []string `json:"addrs"`
	Fingerprint string   `json:"fingerprint"`
	Paired
	Behind []Known `json:"behind,omitempty"` // the computers it was last known to lead to
	Use
	as *tls.Certificate // what this one proves who it is with, as a server
}

// Use is what a computer is for, if this one is its main server. Not Work: it only runs Claude, for
// whoever is connected here. It is given nothing but maybe a login, and can ask for nothing. Work: the
// user works on it, with the to-do list, AWS Vault and skills from here. What could run code here (a
// hook, a skill, a task's text for a check) comes from it only once the user has allowed it, or by
// itself with Trust.
type Use struct {
	Work    bool   `json:"work,omitempty"`
	Trust   bool   `json:"trust,omitempty"`
	Lends   bool   `json:"lends,omitempty"`   // Claude there uses a login from here (tokens.go):
	Account string `json:"account,omitempty"` // of this account
}

// Pair pairs this device, called name, with the server of a link.
func Pair(l Link, name string) (*Remote, error) { return pairAs(l, name, nil) }

func pairAs(l Link, name string, as *tls.Certificate) (*Remote, error) {
	r := &Remote{Name: l.Name, Addrs: l.Addrs, Fingerprint: l.Fingerprint, as: as}
	c, err := r.dial()
	if err != nil {
		return nil, err
	}
	k, hello, err := connect(c, Call{Auth: &Auth{Code: l.Code, Name: name}}, func(*Update, *Overview) {}, func() {})
	if err != nil {
		return nil, err
	}
	k.Close()
	if hello.Paired == nil {
		return nil, errors.New("The other computer did not pair")
	}
	r.Paired = *hello.Paired
	return r, nil
}

// Connect connects to the server. onLost is called only for a connection that was made.
func (r *Remote) Connect(onNews func(*Update, *Overview), onLost func()) (*Client, error) {
	c, err := r.dial()
	if err != nil {
		return nil, err
	}
	return kept(c, Call{Auth: r.auth()}, answerTime, onNews, onLost)
}

func (r *Remote) auth() *Auth { return &Auth{Device: r.Device, Token: r.Token} }

const (
	checkEvery = 15 * time.Second
	answerTime = 10 * time.Second
)

var errOther = errors.New("Another server answers there: its certificate is not the one this device was paired with")

// dial connects to the first of its addresses that answers with its certificate.
func (r *Remote) dial() (net.Conn, error) {
	config := &tls.Config{MinVersion: tls.VersionTLS13,
		InsecureSkipVerify: true, // of the name and who signed it; this is what counts:
		VerifyConnection: func(s tls.ConnectionState) error {
			if len(s.PeerCertificates) == 0 || !same(fingerprint(s.PeerCertificates[0].Raw), r.Fingerprint) {
				return errOther
			}
			return nil
		}}
	if r.as != nil {
		config.Certificates = []tls.Certificate{*r.as}
	}
	type result struct {
		c   net.Conn
		err error
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	results := make(chan result, len(r.Addrs))
	for _, a := range r.Addrs {
		go func() {
			d := tls.Dialer{Config: config}
			c, err := d.DialContext(ctx, "tcp", a)
			results <- result{c, err}
		}()
	}
	var last error
	for i := range r.Addrs {
		got := <-results
		if got.err == nil {
			rest := len(r.Addrs) - i - 1
			go func() { // close the others that still get through
				for range rest {
					if o := <-results; o.err == nil {
						o.c.Close()
					}
				}
			}()
			return got.c, nil
		}
		if last == nil || errors.Is(got.err, errOther) {
			last = got.err
		}
	}
	if last == nil {
		last = errors.New("it has no address")
	}
	if op := (*net.OpError)(nil); errors.As(last, &op) { // without the addresses, which say little
		last = op.Err
	}
	if sys := (*os.SyscallError)(nil); errors.As(last, &sys) {
		last = sys.Err
	}
	if errors.Is(last, context.DeadlineExceeded) || errors.Is(last, os.ErrDeadlineExceeded) {
		last = errors.New("no answer")
	}
	return nil, fmt.Errorf("%s can't be reached: %w", orElse(r.Name, "The other computer"), last)
}

// writeJSON writes a file that only the user can read.
func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return claude.WriteFile(path, append(data, '\n'), 0o600)
}
