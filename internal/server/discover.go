package server

import (
	"cmp"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"os"
	"slices"
	"strings"
	"time"
)

// Servers find each other on the local network: one asks all computers there, by UDP, and those
// that let other devices connect say who they are. Nothing in it can be relied on: anybody can
// answer, with any name. So it only says where a server may be; join.go sees to the rest.

// Found is a server that answered.
type Found struct {
	ID        string `json:"id"` // its certificate's fingerprint
	Name      string `json:"name"`
	Computers int    `json:"computers,omitempty"` // that were added to it
	addr      string
}

// beacon is what they send each other: a question, or the answer to it, which has its N.
type beacon struct {
	Terminus  int    `json:"terminus"` // Protocol
	N         string `json:"n"`
	Answer    bool   `json:"answer,omitempty"`
	ID        string `json:"id,omitempty"`
	Name      string `json:"name,omitempty"`
	Port      int    `json:"port,omitempty"`
	Main      string `json:"main,omitempty"` // its main server, if it isn't one itself
	Computers int    `json:"computers,omitempty"`
}

type heard struct {
	beacon
	from net.IP
}

const (
	findTime  = 1500 * time.Millisecond
	maxBeacon = 1 << 10
	maxFound  = 20
)

// hear opens the UDP port. A question goes out from it, too: a firewall that lets the port in then
// lets the answers in. mu is held.
func (n *network) hear() {
	if n.radio != nil {
		return
	}
	c, err := net.ListenPacket("udp4", net.JoinHostPort("", itoa(n.findPort)))
	if err != nil {
		slog.Warn("other servers can't find this one", "error", err)
		return
	}
	n.radio = c
	go n.hearing(c)
}

// hush closes it. mu is held.
func (n *network) hush() {
	if n.radio != nil {
		n.radio.Close()
		n.radio = nil
	}
}

func (n *network) hearing(c net.PacketConn) {
	buf := make([]byte, maxBeacon)
	for {
		size, from, err := c.ReadFrom(buf)
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			time.Sleep(100 * time.Millisecond)
			continue
		}
		var b beacon
		if json.Unmarshal(buf[:size], &b) != nil || b.Terminus != Protocol || b.N == "" || !nearby(from) {
			continue
		}
		if b.Answer {
			n.mu.Lock()
			w := n.finding[b.N]
			n.mu.Unlock()
			if w != nil {
				select {
				case w <- heard{b, from.(*net.UDPAddr).IP}:
				default:
				}
			}
			continue
		}
		if a := n.beacon(); a != nil && len(b.N) <= 32 {
			a.N = b.N
			if data, err := json.Marshal(a); err == nil {
				c.WriteTo(data, from)
			}
		}
	}
}

// beacon is what this server says of itself; nil: nothing, as others can't connect.
func (n *network) beacon() *beacon {
	main, _ := n.s.main.any()
	computers := len(n.s.others.direct())
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.l == nil {
		return nil
	}
	return &beacon{Terminus: Protocol, Answer: true, ID: fingerprint(n.cert.Certificate[0]), Name: deviceName(hostName()),
		Port: n.set.Port, Main: main, Computers: computers}
}

// find asks for the servers on the local network that this one can be added to: those that have a
// main one themselves are left out.
func (n *network) find() ([]Found, error) {
	id := secret(9)
	w := make(chan heard, 64)
	n.mu.Lock()
	c := n.radio
	if c == nil { // for now only
		var err error
		if c, err = net.ListenPacket("udp4", net.JoinHostPort("", itoa(n.findPort))); err != nil {
			c, err = net.ListenPacket("udp4", ":0")
		}
		if err != nil {
			n.mu.Unlock()
			return nil, err
		}
		defer c.Close()
		go n.hearing(c)
	}
	n.finding[id] = w
	own := "" // it hears its own question
	if n.cert != nil {
		own = fingerprint(n.cert.Certificate[0])
	}
	n.mu.Unlock()
	defer func() {
		n.mu.Lock()
		delete(n.finding, id)
		n.mu.Unlock()
	}()
	question, err := json.Marshal(beacon{Terminus: Protocol, N: id})
	if err != nil {
		return nil, err
	}
	out := []Found{}
	over := time.After(findTime)
	again := time.NewTicker(findTime / 3) // one can get lost
	defer again.Stop()
	for {
		for _, to := range n.everybody(n.findPort) {
			c.WriteTo(question, to)
		}
	wait:
		for {
			select {
			case h := <-w:
				if h.ID == "" || h.ID == own || h.Main != "" || h.Port < 1 || h.Port > 65535 || len(out) == maxFound ||
					slices.ContainsFunc(out, func(f Found) bool { return f.ID == h.ID }) {
					continue
				}
				out = append(out, Found{ID: h.ID, Name: deviceName(h.Name), Computers: max(h.Computers, 0),
					addr: net.JoinHostPort(h.from.String(), itoa(h.Port))})
			case <-again.C:
				break wait
			case <-over:
				slices.SortStableFunc(out, func(a, b Found) int { // the likely one first
					return cmp.Or(cmp.Compare(b.Computers, a.Computers), strings.Compare(a.Name, b.Name))
				})
				n.mu.Lock()
				n.found = out
				n.mu.Unlock()
				return out, nil
			}
		}
	}
}

// everybody is the addresses that reach all computers of the networks this one is in.
func everybody(port int) (out []net.Addr) {
	if to := net.ParseIP(os.Getenv("TERMINUS_TEST_FIND")); to != nil { // a test on one computer, past its firewall
		return []net.Addr{&net.UDPAddr{IP: to, Port: port}}
	}
	all, _ := net.Interfaces()
	for _, i := range all {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagBroadcast == 0 || i.Flags&net.FlagLoopback != 0 || virtual(i.Name) {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if ip, ok := a.(*net.IPNet); ok && ip.IP.To4() != nil {
				to := slices.Clone(ip.IP.To4())
				mask := ip.Mask[len(ip.Mask)-4:]
				for i := range to {
					to[i] |= ^mask[i]
				}
				out = append(out, &net.UDPAddr{IP: to, Port: port})
			}
		}
	}
	return out
}

// findMain is find for the user to choose from. With unasked, only if they should be asked: this
// server has no main one, is none, and they haven't said that it stays by itself.
func (s *Server) findMain(unasked bool) ([]Found, error) {
	if err := s.canJoin(); err != nil {
		if unasked {
			return nil, nil
		}
		return nil, err
	}
	if n := s.net.state(); unasked && (n.Own || len(n.Devices) > 0) {
		return nil, nil
	}
	return s.net.find()
}
