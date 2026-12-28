package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"claude-terminus/internal/server"
)

// Joining a main server from a terminal, and allowing it there (internal/server/join.go).

var stdin = bufio.NewReader(os.Stdin)

// say asks in the terminal; ok is false if nobody answers.
func say(out io.Writer, question string) (answer string, ok bool) {
	fmt.Fprint(out, question)
	line, err := stdin.ReadString('\n')
	return strings.TrimSpace(line), err == nil
}

func atTerminal() bool {
	st, err := os.Stdin.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// chooseMain has the user choose between the servers on the network and none. joined: this one is
// connected to one now.
func chooseMain(out io.Writer, found []server.Found) (joined bool, err error) {
	fmt.Fprintln(out, "Other Claude Terminus servers on this network:")
	for i, f := range found {
		has := ""
		if f.Computers > 0 {
			has = fmt.Sprintf(" (computers added to it: %d)", f.Computers)
		}
		fmt.Fprintf(out, "  %d  connect to %s%s\n", i+1, f.Name, has)
	}
	fmt.Fprint(out, "  0  run as its own main server\n\n"+
		"Connected, this computer only runs Claude: its sessions can be used, and commands run, from there. If you also work here, that\n"+
		"is set on the main server; it then shares its to-do list, AWS Vault and skills.\n")
	for {
		answer, ok := say(out, "Which? ")
		if !ok {
			return false, nil
		}
		n, err := strconv.Atoi(answer)
		switch {
		case err != nil || n < 0 || n > len(found):
		case n == 0:
			_, err := ask(server.Call{Do: "own-main", Now: true})
			return false, err
		default:
			return true, joinMain(out, found[n-1])
		}
	}
}

func joinMain(out io.Writer, f server.Found) error {
	r, err := ask(server.Call{Do: "join", Text: f.ID})
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "\nThe code of this computer:  %s\n\nOn %s, click the notification “%s wants to join” and type it there.\n"+
		"Without the app: terminus-server allow. Waiting (Ctrl+C stops)…\n", r.Text, f.Name, server.HostName())
	if _, err := ask(server.Call{Do: "join-wait"}); err != nil {
		return err
	}
	for {
		code, ok := say(out, "The code that "+f.Name+" shows now (if it shows none, press Ctrl+C: something else has answered): ")
		if !ok {
			ask(server.Call{Do: "join-stop"})
			return errors.New("not connected")
		}
		_, err := ask(server.Call{Do: "join-done", Code: code})
		if server.WrongCode(err) {
			fmt.Fprintln(out, err.Error()+".")
			continue
		}
		if err == nil {
			fmt.Fprintf(out, "Connected. %s is the main server now.\n", f.Name)
		}
		return err
	}
}

func join(out io.Writer) error {
	r, err := ask(server.Call{Do: "find-main", Now: true})
	if err != nil {
		return err
	}
	if len(r.Found) == 0 {
		return errors.New("no other server was found. The main one has to let other devices connect, and a firewall there its port, for TCP and UDP (with ufw: sudo ufw allow 47821). Without that: terminus-server pair here, and add the link there")
	}
	_, err = chooseMain(out, r.Found)
	return err
}

// allow is for the main server: the computers that ask to join it.
func allow(out io.Writer) error {
	r, err := ask(server.Call{Do: "joins"})
	if err != nil {
		return err
	}
	if len(r.Joins) == 0 {
		fmt.Fprintln(out, "No computer asks to join. Start there, with: terminus-server join")
	}
	for _, j := range r.Joins {
		fmt.Fprintf(out, "%s wants to join. %s\n", j.Name, j.Text())
		for {
			code, ok := say(out, "Its code (or no): ")
			if !ok {
				return nil
			}
			no := strings.HasPrefix(strings.ToLower(code), "n")
			use := newUse()
			r, err := ask(server.Call{Do: "join-allow", Text: j.ID, Code: code, Now: !no, Use: use})
			if server.WrongCode(err) {
				fmt.Fprintln(out, err.Error()+".")
				continue
			}
			if err != nil {
				return err
			}
			if no {
				fmt.Fprintln(out, "Not allowed.")
			} else {
				fmt.Fprintf(out, "Now type this on %s:  %s\nIt will only run Claude%s. If you work on it too: terminus-server use %q work\n", j.Name, r.Text, withLogin(use.Lends), j.Name)
			}
			break
		}
	}
	return nil
}
