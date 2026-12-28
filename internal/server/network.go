package server

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"claude-terminus/internal/claude"
)

// Other devices on the local network can use the sessions here, once the user turned that on and
// paired them. What they send and get is encrypted (TLS 1.3). A device knows the server by its
// certificate, which the pairing link has the fingerprint of; the server knows a device by a token
// that it got when it was paired, and another server by its certificate too. A paired device can do what the user can: Claude, and ! commands,
// run here for it.

const (
	defaultPort = 47821
	pairTime    = 10 * time.Minute // how long a pairing link is good for; it is for one device
	greetTime   = 10 * time.Second // for a connection to say who it is
	maxGreeting = 4 << 10
	maxStrange  = 32 // connections at a time that didn't say who they are yet
)

// Device is one that was paired.
type Device struct {
	ID    string    `json:"id"`
	Name  string    `json:"name"`
	Hash  string    `json:"hash,omitempty"` // of its token, which only the device has
	Key   string    `json:"key,omitempty"`  // the fingerprint of its certificate, if it is a server: it must prove that it has that
	Added time.Time `json:"added"`
	Seen  time.Time `json:"seen"`
	Here  bool      `json:"here,omitempty"` // connected now; not kept
}

// Network is how the server is reached from other devices.
type Network struct {
	On      bool     `json:"on"`
	Port    int      `json:"port"`
	Devices []Device `json:"devices,omitempty"`
	Error   string   `json:"error,omitempty"` // why it can't be reached; not kept
	Own     bool     `json:"own,omitempty"`   // the user wants no main server for it (join.go)
}

// Auth is what a device says of itself with its hello: its token, or the code of a pairing link
// and its name.
type Auth struct {
	Device string `json:"device,omitempty"`
	Token  string `json:"token,omitempty"`
	Code   string `json:"code,omitempty"`
	Name   string `json:"name,omitempty"`
}

type network struct {
	s   *Server
	dir string // the settings, and the certificate with its key

	mu      sync.Mutex
	set     Network
	cert    *tls.Certificate
	l       net.Listener
	round   int // of listening: an earlier one gives up
	code    string
	until   time.Time // the code's end
	conns   map[*conn]string
	strange chan struct{}

	radio     net.PacketConn // to be found by other servers, and to find them (discover.go)
	findPort  int
	everybody func(port int) []net.Addr
	finding   map[string]chan heard
	found     []Found // the last time
}

func networkDir() string { return filepath.Join(claude.StateHome(), "claude-terminus", "network") }

// SavedNetwork is what is kept of it, and TurnLater turns it on or off for the next server that
// starts: for when the one that runs is of a version that doesn't know of it.
func SavedNetwork() *Network {
	set := newNetwork(nil, networkDir()).set
	for i := range set.Devices {
		set.Devices[i].Hash = ""
	}
	return &set
}

func TurnLater(on bool) error {
	n := newNetwork(nil, networkDir())
	n.set.On = on
	return n.save()
}

func newNetwork(s *Server, dir string) *network {
	n := &network{s: s, dir: dir, conns: map[*conn]string{}, strange: make(chan struct{}, maxStrange),
		findPort: defaultPort, everybody: everybody, finding: map[string]chan heard{}}
	claude.ReadJSON(n.file(), &n.set)
	n.set.Error = ""
	if n.set.Port == 0 {
		n.set.Port = defaultPort
	}
	return n
}

func (n *network) file() string { return filepath.Join(n.dir, "network.json") }

// save keeps the settings. mu is held.
func (n *network) save() error {
	kept := n.set
	kept.Error = ""
	if err := os.MkdirAll(n.dir, 0o700); err != nil {
		return err
	}
	return writeJSON(n.file(), kept)
}

// open listens, if it is turned on.
func (n *network) open() {
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.set.On || n.l != nil {
		return
	}
	n.round++
	n.set.Error = ""
	cert, err := certificate(n.dir)
	if err != nil {
		n.fail(err)
		return
	}
	n.cert = cert
	if err := n.listen(n.set.Port); err == nil {
		return
	}
	// The server before this one may have it for another moment.
	n.set.Error = fmt.Sprintf("Port %d is in use", n.set.Port)
	round := n.round
	go func() {
		for range 20 {
			time.Sleep(500 * time.Millisecond)
			n.mu.Lock()
			if n.round != round || n.l != nil {
				n.mu.Unlock()
				return
			}
			err := n.listen(n.set.Port)
			n.mu.Unlock()
			if err == nil {
				return
			}
		}
		n.mu.Lock()
		defer n.mu.Unlock()
		if n.round != round || n.l != nil {
			return
		}
		err := errors.New(n.set.Error)
		if len(n.set.Devices) == 0 { // none knows the port: another one will do
			err = n.listen(0)
		}
		if err != nil {
			n.fail(err)
		}
	}()
}

func (n *network) fail(err error) {
	n.set.Error = err.Error()
	slog.Error("other devices can't connect", "error", err)
}

// listen starts to. mu is held.
func (n *network) listen(port int) error {
	l, err := net.Listen("tcp", ":"+strconv.Itoa(port))
	if err != nil {
		return err
	}
	n.l, n.set.Error = l, ""
	if got := l.Addr().(*net.TCPAddr).Port; got != n.set.Port {
		n.set.Port = got
		if err := n.save(); err != nil {
			slog.Error("the network settings were not saved", "error", err)
		}
	}
	slog.Info("other devices can connect", "port", n.set.Port)
	config := &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{*n.cert},
		ClientAuth: tls.RequestClientCert} // nobody signed it: admit and join.go see whose it is
	go n.accept(l, config)
	n.hear()
	return nil
}

func (n *network) accept(l net.Listener, config *tls.Config) {
	for {
		c, err := l.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil { // e.g. too many files are open
			time.Sleep(100 * time.Millisecond)
			continue
		}
		if !nearby(c.RemoteAddr()) {
			c.Close()
			continue
		}
		select {
		case n.strange <- struct{}{}:
			go n.s.serveDevice(tls.Server(c, config))
		default:
			c.Close()
		}
	}
}

// close stops listening, and ends the devices' connections.
func (n *network) close() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.round++
	if n.l != nil {
		n.l.Close()
		n.l = nil
	}
	n.hush()
	n.set.Error, n.code = "", ""
	for k := range n.conns {
		k.c.Close()
	}
}

// turn turns it on or off.
func (n *network) turn(on bool) error {
	n.mu.Lock()
	n.set.On = on
	err := n.save()
	n.mu.Unlock()
	if on && err == nil {
		n.open()
	} else {
		n.close()
	}
	return err
}

// state is for the app here to show.
func (n *network) state() *Network {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := n.set
	out.Devices = slices.Clone(out.Devices)
	for i := range out.Devices {
		d := &out.Devices[i]
		d.Hash = ""
		for _, id := range n.conns {
			d.Here = d.Here || id == d.ID
		}
	}
	return &out
}

// link makes a new pairing link. The one before is no good any more.
func (n *network) link() (string, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.l == nil {
		return "", errors.New(orElse(n.set.Error, "Other devices can't connect: it is turned off"))
	}
	n.code, n.until = secret(16), time.Now().Add(pairTime)
	host, _ := os.Hostname()
	host, _, _ = strings.Cut(host, ".")
	return Link{Addrs: addresses(host, n.set.Port), Fingerprint: fingerprint(n.cert.Certificate[0]), Code: n.code, Name: host}.String(), nil
}

var errStranger = errors.New("This device is not paired, or was removed")

// admit checks who a connection is, and pairs a new device.
func (n *network) admit(k *conn, a *Auth) (paired *Paired, err error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if a == nil || n.l == nil {
		return nil, errStranger
	}
	if n.s.others.onlyRuns(peerKey(k.c)) {
		return nil, errors.New("This computer only runs Claude for the other one, and can't use it")
	}
	now := time.Now()
	if a.Code != "" {
		if n.code == "" || now.After(n.until) || !same(a.Code, n.code) {
			return nil, errors.New("This pairing code was used already, or is too old. Make a new one")
		}
		n.code = ""
		token := secret(32)
		d := Device{ID: secret(9), Name: deviceName(a.Name), Hash: hashOf(token), Key: peerKey(k.c), Added: now, Seen: now}
		n.set.Devices = append(n.set.Devices, d)
		if err := n.save(); err != nil {
			n.set.Devices = n.set.Devices[:len(n.set.Devices)-1]
			return nil, err
		}
		slog.Info("a device was paired", "name", d.Name, "from", k.c.RemoteAddr())
		n.conns[k] = d.ID
		return &Paired{Device: d.ID, Token: token}, nil
	}
	for i := range n.set.Devices {
		d := &n.set.Devices[i]
		if d.ID == a.Device && same(hashOf(a.Token), d.Hash) {
			switch key := peerKey(k.c); {
			case d.Key == "":
				d.Key = key // paired before servers had to show one
			case !same(key, d.Key):
				slog.Warn("a device came with another key than it was paired with", "name", d.Name, "from", k.c.RemoteAddr())
				return nil, errStranger
			}
			d.Seen = now
			n.conns[k] = d.ID
			return nil, n.save()
		}
	}
	return nil, errStranger
}

func (n *network) deviceOf(k *conn) string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.conns[k]
}

func (n *network) has(id string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.ContainsFunc(n.set.Devices, func(d Device) bool { return d.ID == id })
}

func (n *network) gone(k *conn) {
	n.mu.Lock()
	defer n.mu.Unlock()
	delete(n.conns, k)
}

// remove forgets a device, and ends its connections.
func (n *network) remove(id string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.set.Devices = slices.DeleteFunc(n.set.Devices, func(d Device) bool { return d.ID == id })
	for k, of := range n.conns {
		if of == id {
			k.c.Close()
		}
	}
	return n.save()
}

// leave forgets the device of a connection, which asked for it.
func (n *network) leave(k *conn) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	id := n.conns[k]
	n.set.Devices = slices.DeleteFunc(n.set.Devices, func(d Device) bool { return d.ID == id })
	return n.save()
}

// --- small things -------------------------------------------------------------------

func orElse(s, other string) string {
	if s == "" {
		return other
	}
	return s
}

func secret(bytes int) string {
	b := make([]byte, bytes)
	rand.Read(b) // never fails
	return base64.RawURLEncoding.EncodeToString(b)
}

func hashOf(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

func same(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

// deviceName is a name as it can be shown: one line, not long.
func deviceName(name string) string {
	name = strings.Join(strings.Fields(strings.ToValidUTF8(name, "")), " ")
	if r := []rune(name); len(r) > 60 {
		name = string(r[:60])
	}
	return orElse(name, "Unnamed device")
}

// peerKey is the fingerprint of the certificate at the other end, whose key TLS made it prove; "":
// it has none.
func peerKey(c net.Conn) string {
	t, ok := c.(*tls.Conn)
	if !ok {
		return ""
	}
	if certs := t.ConnectionState().PeerCertificates; len(certs) > 0 {
		return fingerprint(certs[0].Raw)
	}
	return ""
}

func fingerprint(cert []byte) string {
	h := sha256.Sum256(cert)
	return base64.RawURLEncoding.EncodeToString(h[:])
}

// certificate reads the server's certificate, or makes it.
func certificate(dir string) (*tls.Certificate, error) {
	path := filepath.Join(dir, "certificate.pem") // with its key
	if data, err := os.ReadFile(path); err == nil {
		c, err := tls.X509KeyPair(data, data)
		if err != nil { // a new one would lock out every device: the user should know
			return nil, fmt.Errorf("%s can't be read: %w", path, err)
		}
		return &c, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return nil, err
	}
	// Devices know it by its fingerprint: nobody looks at the name or the dates.
	template := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: "Claude Terminus"},
		NotBefore: time.Now().Add(-24 * time.Hour), NotAfter: time.Now().AddDate(50, 0, 0),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	cert, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	private, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	data := append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private})...)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := claude.WriteFile(path, data, 0o600); err != nil {
		return nil, err
	}
	c, err := tls.X509KeyPair(data, data)
	return &c, err
}

// nearby is whether an address is of the local network, or of a VPN that this computer is in.
func nearby(a net.Addr) bool {
	t, ok := a.(interface{ AddrPort() netip.AddrPort }) // of TCP and UDP
	if !ok {
		return false
	}
	ip := t.AddrPort().Addr().Unmap().WithZone("")
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
		return true
	}
	all, _ := net.InterfaceAddrs() // IPv6 has no private ones as a rule: the same subnet, then
	for _, a := range all {
		if p, err := netip.ParsePrefix(a.String()); err == nil && p.Bits() > 0 && p.Contains(ip) {
			return true
		}
	}
	return false
}

// addresses are where this computer is reached: first the one it goes to the internet from, then
// its name, which stays when the address changes.
func addresses(host string, port int) (out []string) {
	add := func(host string) {
		if a := net.JoinHostPort(host, strconv.Itoa(port)); !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	if c, err := net.Dial("udp4", "192.0.2.1:9"); err == nil { // sends nothing
		add(c.LocalAddr().(*net.UDPAddr).IP.String())
		c.Close()
	}
	if host != "" {
		add(host + ".local")
	}
	all, _ := net.Interfaces()
	for _, i := range all {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 || virtual(i.Name) {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if ip, ok := a.(*net.IPNet); ok && ip.IP.To4() != nil && len(out) < 5 {
				add(ip.IP.String())
			}
		}
	}
	return out
}

// virtual networks are those of containers and virtual machines.
func virtual(name string) bool {
	for _, p := range []string{"docker", "br-", "veth", "virbr", "vmnet", "bridge", "lxc", "cni"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}
