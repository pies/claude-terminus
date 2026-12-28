// Terminus-server runs Claude sessions without a window, for the apps that connect to it. It needs
// no GTK: with it alone, a computer without the desktop app is set up and paired from a terminal.
// On a computer with the desktop app, "claude-terminus serve" is the same server.
package main

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/skip2/go-qrcode"

	"claude-terminus/internal/bugs"
	"claude-terminus/internal/claude"
	"claude-terminus/internal/server"
	"claude-terminus/internal/service"
	"claude-terminus/internal/todo"
	"claude-terminus/internal/vault"
)

const usage = `terminus-server runs Claude sessions on this computer for Claude Terminus on another one.

  terminus-server install      start it now and with the computer, and pair the first device
  terminus-server pair         a link to pair another device with
  terminus-server join         look for a main server on the network, and connect to it
  terminus-server allow        on the main server: let the computer in that asks to join
  terminus-server devices      the paired devices
  terminus-server remove NAME  a device can't connect any more
  terminus-server add LINK     use the sessions of another computer through this one
  terminus-server computers    those computers
  terminus-server forget NAME  not that one any more
  terminus-server use NAME FOR what for: claude (it only runs Claude, and gets nothing from
                               here) or work (it gets the to-do list, AWS Vault and skills)
  terminus-server token        make the Claude login that other computers can get from here
  terminus-server login NAME FROM  which login Claude has there: mine (from here), or own
  terminus-server vault        the aws-vault command that gives sessions access to AWS;
                               add one to set it: vault 'aws-vault exec work', or off
  terminus-server claude       the version of Claude Code here and on those computers;
                               claude update installs the newest, and sessions go on with it
  terminus-server todo         the to-do list that it keeps: see terminus-server todo --help
  terminus-server status       whether it runs, and on what port
  terminus-server uninstall    stop it, and don't start it any more
  terminus-server serve        run it here, until Ctrl+C

"install" again updates it. It waits for sessions that work: --now stops them instead.
`

func main() {
	words := os.Args[1:]
	if len(words) == 0 {
		fmt.Print(usage)
		os.Exit(2)
	}
	cwd, _ := os.Getwd()
	switch words[0] {
	case "serve":
		os.Exit(server.Run())
	case "todo":
		if name := server.ListKeeper(); name != "" {
			fmt.Fprintf(os.Stderr, "terminus-server todo: the to-do list is on %s, the main server\n", name)
			os.Exit(1)
		}
		os.Exit(todo.CLI(words[1:], cwd, os.Stdout, os.Stderr))
	case "mcp": // for the sessions of a to-do list
		if err := todo.MCP(os.Stdin, os.Stdout, cwd, server.AskMCP); err != nil {
			fmt.Fprintln(os.Stderr, "terminus-server mcp:", err)
			os.Exit(1)
		}
		return
	}
	if err := run(words, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "terminus-server: "+err.Error())
		os.Exit(1)
	}
}

func run(words []string, out io.Writer) error {
	now := slices.Contains(words, "--now")
	words = slices.DeleteFunc(slices.Clone(words), func(w string) bool { return w == "--now" })
	name := strings.Join(words[1:], " ")
	if name != "" && !slices.Contains([]string{"remove", "add", "forget", "use", "token", "login", "vault", "claude"}, words[0]) {
		return fmt.Errorf("%q takes no %q. See terminus-server help", words[0], name)
	}
	switch words[0] {
	case "install":
		return install(out, now)
	case "uninstall":
		return uninstall(out)
	case "pair":
		return pair(out)
	case "join":
		return join(out)
	case "allow":
		return allow(out)
	case "devices":
		return devices(out)
	case "remove":
		return remove(out, name)
	case "add":
		return add(out, name)
	case "computers":
		return computers(out)
	case "forget":
		return forget(out, name)
	case "use":
		return use(out, name)
	case "token":
		return token(out, name)
	case "login":
		return login(out, name)
	case "vault":
		return setVault(out, name)
	case "claude":
		return claudeCode(out, name)
	case "status":
		return status(out)
	case "version", "--version":
		fmt.Fprintln(out, bugs.Version())
	case "help", "--help", "-h":
		fmt.Fprint(out, usage)
	default:
		return fmt.Errorf("there is no command %q. See terminus-server help", words[0])
	}
	return nil
}

var errNone = errors.New("the server doesn't run. Start it with: terminus-server install")

// connect connects to the server that runs on this computer, which can be the desktop app's.
func connect() (*server.Client, error) {
	c, err := net.Dial("unix", server.Socket())
	if err != nil {
		return nil, errNone
	}
	return server.Connect(c, func(*server.Update, *server.Overview) {}, func() {})
}

func ask(c server.Call) (*server.Reply, error) {
	k, err := connect()
	if err != nil {
		return nil, err
	}
	defer k.Close()
	return k.Call(c)
}

func network(c server.Call) (*server.Network, error) {
	r, err := ask(c)
	if err != nil {
		return nil, err
	}
	if r.Network == nil {
		return nil, errors.New("the server that runs is too old: update it")
	}
	return r.Network, nil
}

// reachable turns the network on, and waits until other devices can connect.
func reachable() (n *server.Network, err error) {
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(300 * time.Millisecond) {
		if n, err = network(server.Call{Do: "network"}); err != nil {
			continue // it is starting
		}
		if !n.On {
			n, err = network(server.Call{Do: "network", Text: "on"})
		}
		if err == nil && n.On && n.Error == "" {
			return n, nil
		}
	}
	if err == nil {
		err = errors.New("other devices can't connect: " + n.Error)
	}
	return nil, err
}

// pair prints a link to pair a device with, and waits until one did.
func pair(out io.Writer) error {
	if err := runs(); err != nil {
		return err
	}
	before, err := reachable()
	if err != nil {
		return err
	}
	r, err := ask(server.Call{Do: "pair"})
	if err != nil {
		return err
	}
	if code, err := qrcode.New(r.Link, qrcode.Low); err == nil {
		fmt.Fprintln(out, code.ToSmallString(false))
	}
	fmt.Fprintf(out, "On the other computer: Claude Terminus > Preferences > Add a Computer…, and paste this link.\n"+
		"If that one has only the server: terminus-server add 'the link'\n"+
		"It works once, for 10 minutes. Who has it can use this computer: don't share it.\n\n%s\n\n", r.Link)
	fmt.Fprintf(out, "Waiting for the device (Ctrl+C stops waiting; the link stays good)…\n")
	for end := time.Now().Add(10 * time.Minute); time.Now().Before(end); time.Sleep(time.Second) {
		n, err := network(server.Call{Do: "network"})
		if err != nil {
			return err
		}
		for _, d := range n.Devices {
			if !slices.ContainsFunc(before.Devices, func(o server.Device) bool { return o.ID == d.ID }) {
				fmt.Fprintf(out, "Paired with %s.\n", d.Name)
				return nil
			}
		}
	}
	return fmt.Errorf("no device came. If the other one can't reach this computer, a firewall may have to let port %d in", before.Port)
}

func runs() error {
	k, err := connect()
	if err != nil {
		return err
	}
	k.Close()
	return nil
}

func devices(out io.Writer) error {
	n := server.SavedNetwork()
	if now, err := network(server.Call{Do: "network"}); err == nil {
		n = now
	}
	if len(n.Devices) == 0 {
		fmt.Fprintln(out, "No device is paired. Pair one with: terminus-server pair")
	}
	for _, d := range n.Devices {
		when := "last connected " + claude.Ago(d.Seen)
		if d.Here {
			when = "connected"
		}
		fmt.Fprintf(out, "%s  (%s, %s)\n", d.Name, d.ID, when)
	}
	return nil
}

func remove(out io.Writer, name string) error {
	if name == "" {
		return errors.New("which device? See terminus-server devices")
	}
	n, err := network(server.Call{Do: "network"})
	if err != nil {
		return err
	}
	d, err := named(n.Devices, name)
	if err != nil {
		return err
	}
	if _, err := network(server.Call{Do: "unpair", Text: d.ID}); err != nil {
		return err
	}
	fmt.Fprintf(out, "Removed %s.\n", d.Name)
	return nil
}

// named finds a device by its name or, if several have that, its ID.
func named(all []server.Device, name string) (found server.Device, err error) {
	count := 0
	for _, d := range all {
		if d.ID == name {
			return d, nil
		}
		if strings.EqualFold(d.Name, name) {
			found = d
			count++
		}
	}
	switch count {
	case 0:
		return found, fmt.Errorf("no device is called %q. See terminus-server devices", name)
	case 1:
		return found, nil
	}
	return found, fmt.Errorf("%d devices are called %q: use the ID that terminus-server devices shows", count, name)
}

// add pairs this server with another one: who is paired with this one can then use both.
func add(out io.Writer, link string) error {
	if link == "" {
		return errors.New("which link? On the other computer: terminus-server pair. Put it in quotes here")
	}
	l, err := server.ParseLink(link)
	if err != nil {
		return fmt.Errorf("%w. Put it in quotes: a shell stops at the & in it", err)
	}
	r, err := ask(server.Call{Do: "add-computer", Text: link, Use: newUse()})
	if err != nil {
		return err
	}
	for _, c := range r.Computers {
		if c.ID == l.Fingerprint {
			fmt.Fprintf(out, "Added %s. The apps that are paired with this server can use its sessions now.\n"+
				"It only runs Claude%s. If you work on it too: terminus-server use %q work\n", c.Name, withLogin(c.Lends), c.Name)
		}
	}
	return nil
}

func computers(out io.Writer) error {
	r, err := ask(server.Call{Do: "computers"})
	if err != nil {
		return err
	}
	if len(r.Computers) == 0 {
		fmt.Fprintln(out, "No other computer. Add one with: terminus-server add LINK")
	}
	states := make([]string, len(r.Computers))
	var all sync.WaitGroup
	for i, c := range r.Computers {
		all.Go(func() {
			states[i] = "connected"
			k, err := server.Through(c.Way, func(*server.Update, *server.Overview) {}, func() {})
			if err != nil {
				states[i] = err.Error()
				return
			}
			k.Close()
		})
	}
	all.Wait()
	for i, c := range r.Computers {
		via := ""
		if c.Via != "" {
			via = ", through " + c.Via
		} else if c.Work {
			via = ", for work"
		} else {
			via = ", only runs Claude"
		}
		if c.Lends {
			via += ", with a login from here"
		}
		fmt.Fprintf(out, "%s  (%s%s)\n", c.Name, states[i], via)
	}
	return nil
}

// use says what a computer is for.
func use(out io.Writer, words string) error {
	i := strings.LastIndex(words, " ")
	if i < 0 || words[i+1:] != "claude" && words[i+1:] != "work" {
		return errors.New("which computer, and for what? For example: terminus-server use laptop work")
	}
	name, work := strings.TrimSpace(words[:i]), words[i+1:] == "work"
	r, err := ask(server.Call{Do: "computers"})
	if err != nil {
		return err
	}
	for _, c := range r.Computers {
		if !strings.EqualFold(c.Name, name) || c.Via != "" {
			continue
		}
		if _, err := ask(server.Call{Do: "computer-kind", Text: c.ID, Use: &server.Use{Work: work, Lends: c.Lends, Account: c.Account}}); err != nil {
			return err
		}
		if work {
			fmt.Fprintf(out, "%s gets the to-do list and AWS Vault from here now. What skills it shares is chosen in the desktop app.\n", c.Name)
		} else {
			fmt.Fprintf(out, "%s only runs Claude now.\n", c.Name)
		}
		return nil
	}
	return fmt.Errorf("no computer is called %q here. See terminus-server computers", name)
}

func withLogin(lends bool) string {
	if lends {
		return ", with your login from here"
	}
	return ", and gets nothing from here"
}

// newUse is what a new computer is for: it only runs Claude, with a login from here if there is one.
func newUse() *server.Use {
	r, err := ask(server.Call{Do: "claude-token"})
	return &server.Use{Lends: err == nil && slices.ContainsFunc(r.Tokens, func(t server.Token) bool { return t.Account == "" })}
}

// token makes the login that other computers get, with Claude Code's own command for it.
func token(out io.Writer, account string) error {
	if err := runs(); err != nil {
		return err
	}
	if !atTerminal() {
		return errors.New("run this in a terminal")
	}
	fmt.Fprintln(out, "Other computers get a token, not your login: it is good for Claude only, for a year.\nLog in in the browser, and copy the token that shows then.")
	cmd := exec.Command(claude.Shell(), "-lc", "exec claude setup-token")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("claude setup-token: %w", err)
	}
	text, _ := say(out, "Paste the token: ")
	if text == "" {
		return errors.New("no token was given")
	}
	if _, err := ask(server.Call{Do: "claude-token", Text: "check", Key: account, Code: text}); err != nil {
		return err
	}
	fmt.Fprintln(out, "Saved. Give it to a computer with: terminus-server login NAME mine")
	return nil
}

func login(out io.Writer, words string) error {
	i := strings.LastIndex(words, " ")
	if i < 0 || words[i+1:] != "mine" && words[i+1:] != "own" {
		return errors.New("which computer, and which login? For example: terminus-server login attic mine")
	}
	name, mine := strings.TrimSpace(words[:i]), words[i+1:] == "mine"
	if mine && !newUse().Lends {
		return errors.New("there is no login to give yet. Make one with: terminus-server token")
	}
	r, err := ask(server.Call{Do: "computers"})
	if err != nil {
		return err
	}
	for _, c := range r.Computers {
		if strings.EqualFold(c.Name, name) && c.Via == "" {
			_, err := ask(server.Call{Do: "computer-kind", Text: c.ID, Use: &server.Use{Work: c.Work, Trust: c.Trust, Lends: mine}})
			if err == nil {
				fmt.Fprintf(out, "Claude on %s uses %s now.\n", c.Name, map[bool]string{true: "a login from here", false: "its own login"}[mine])
			}
			return err
		}
	}
	return fmt.Errorf("no computer is called %q here. See terminus-server computers", name)
}

func forget(out io.Writer, name string) error {
	r, err := ask(server.Call{Do: "computers"})
	if err != nil {
		return err
	}
	for _, c := range r.Computers {
		if !strings.EqualFold(c.Name, name) {
			continue
		}
		if c.Via != "" {
			return fmt.Errorf("%s comes with %s: forget it there", c.Name, c.Via)
		}
		if _, err := ask(server.Call{Do: "forget-computer", Text: c.ID}); err != nil {
			return err
		}
		fmt.Fprintf(out, "Forgot %s.\n", c.Name)
		return nil
	}
	return fmt.Errorf("no computer is called %q. See terminus-server computers", name)
}

func status(out io.Writer) error {
	n, err := network(server.Call{Do: "network"})
	if err != nil {
		return err
	}
	switch {
	case !n.On:
		fmt.Fprintln(out, "It runs. Other devices can't connect: that is turned off. Turn it on with: terminus-server pair")
	case n.Error != "":
		fmt.Fprintf(out, "It runs. Other devices can't connect: %s.\n", n.Error)
	default:
		fmt.Fprintf(out, "It runs. Other devices can connect on port %d.\n", n.Port)
	}
	if name := server.ListKeeper(); name != "" {
		fmt.Fprintf(out, "The to-do list is on %s, the main server.\n", name)
	}
	if name := server.OnlyRunsFor(); name != "" {
		fmt.Fprintf(out, "It runs Claude for %s, the main server.\n", name)
	}
	if !service.On() {
		fmt.Fprintln(out, "It isn't set up to start with the computer. For that: terminus-server install")
	}
	return devices(out)
}

// setVault says or sets which aws-vault command new sessions get their access to AWS from.
func setVault(out io.Writer, command string) error {
	if keeper, _ := server.LentVault(""); keeper != "" {
		if command != "" {
			return fmt.Errorf("sessions here use the AWS Vault of %s, the main server: set it there", keeper)
		}
		fmt.Fprintf(out, "Sessions here use the AWS Vault of %s, the main server, with what is set there.\n", keeper)
		return nil
	}
	now, _ := server.SavedVault("")
	switch {
	case command == "off":
		now.On = false
	case command != "":
		if _, ok := vault.Parse(command); !ok {
			return fmt.Errorf("%q is no command for aws-vault, such as: aws-vault exec work", command)
		}
		now = server.VaultSettings{Command: command, On: true}
	}
	if command != "" {
		if appHere() {
			return errors.New("the desktop app is used here: set it in its Preferences")
		}
		if err := server.SetVault(now); err != nil {
			return err
		}
	}
	if !now.On {
		fmt.Fprintln(out, "Sessions get no access to AWS.")
		return nil
	}
	fmt.Fprintf(out, "New sessions get access to AWS from: %s\nWhat it asks shows in the apps that are connected.\n", now.Command)
	return nil
}

// claudeCode says which Claude Code this computer and those behind it have, or updates them.
func claudeCode(out io.Writer, what string) error {
	if what != "" && what != "update" {
		return fmt.Errorf("claude takes no %q, only: claude update", what)
	}
	c, err := net.Dial("unix", server.Socket())
	if err != nil {
		return errNone
	}
	news := make(chan *server.ClaudeCodes, 100)
	k, err := server.Connect(c, func(u *server.Update, _ *server.Overview) {
		if u != nil && u.Claude != nil {
			news <- u.Claude
		}
	}, func() { close(news) })
	if err != nil {
		return err
	}
	defer k.Close()
	if !k.Updates {
		return errors.New("the server that runs is too old: update it")
	}
	if _, err := k.Call(server.Call{Do: "claude"}); err != nil {
		return err
	}
	now, ok := <-news
	if !ok {
		return server.ErrLost
	}
	var failed error
	for _, c := range now.All {
		name := cmp.Or(c.Computer, "This computer")
		switch {
		case c.Have == "":
			fmt.Fprintf(out, "%s: no Claude Code is known. A server that just started looks for it first.\n", name)
		case c.Out == "":
			fmt.Fprintf(out, "%s: Claude Code %s. No newer one is known.\n", name, c.Have)
		case what == "":
			fmt.Fprintf(out, "%s: Claude Code %s. %s is out: terminus-server claude update\n", name, c.Have, c.Out)
		default:
			fmt.Fprintf(out, "%s: updating Claude Code %s to %s…\n", name, c.Have, c.Out)
			if r, err := k.Call(server.Call{Do: "claude-update", Text: c.Computer}); err != nil {
				failed = errors.New("not every computer was updated")
				fmt.Fprintf(out, "%s: %s\n", name, err)
			} else {
				fmt.Fprintf(out, "%s: %s.\n", name, r.Text)
			}
		}
	}
	return failed
}

func appHere() bool {
	_, err := os.Stat(filepath.Join(claude.StateHome(), "claude-terminus", "state.json"))
	return err == nil
}
