package shell

import (
	"strings"
	"testing"
	"time"
)

func TestScreen(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"lines", "a\r\nb\r\n", "a\nb"},
		{"colours and titles", "\x1b]0;title\x07\x1b[1;31mred\x1b[0m\x1b(B ok", "red ok"},
		{"progress", "10%\r50%\r100%\r\ndone", "100%\ndone"},
		{"erased line", "downloading\r\x1b[Kok", "ok"},
		{"lines rewritten", "a: wait\r\nb: wait\r\n\x1b[2A\x1b[2Ka: ok\r\n\x1b[2Kb: ok\r\n", "a: ok\nb: ok"},
		{"backspace", "abc\b\bX", "aXc"},
		{"tab", "a\tb", "a       b"},
		{"clear", "old\r\n\x1b[H\x1b[2Jnew", "new"},
		{"clear below", "a\r\nb\r\nc\x1b[1A\r\x1b[J", "a"},
		{"kept indent", "\r\n  a  \r\n", "  a"},
	} {
		var whole, bytes Screen
		whole.Write([]byte(c.in))
		for i := range len(c.in) {
			bytes.Write([]byte{c.in[i]})
		}
		if got := whole.Text(0); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		if got := bytes.Text(0); got != c.want {
			t.Errorf("%s, byte by byte: %q, want %q", c.name, got, c.want)
		}
	}
	var s Screen
	for _, b := range []byte("zażółć") {
		s.Write([]byte{b})
	}
	if s.Text(0) != "zażółć" {
		t.Errorf("cut characters: %q", s.Text(0))
	}
	s = Screen{}
	s.Write([]byte(strings.Repeat("x\n", maxLines+50) + "end"))
	if len(s.lines) != maxLines || s.Text(1) != "end" {
		t.Errorf("long output: %d lines, ends with %q", len(s.lines), s.Text(1))
	}
}

func run(t *testing.T, command string) (*Command, chan int) {
	t.Helper()
	end := make(chan int, 1)
	c, err := Start("/bin/bash", command, t.TempDir(), nil, func() {}, func(code int) { end <- code })
	if err != nil {
		t.Fatal(err)
	}
	return c, end
}

func exit(t *testing.T, end chan int) int {
	t.Helper()
	select {
	case code := <-end:
		return code
	case <-time.After(10 * time.Second):
		t.Fatal("did not end")
		return 0
	}
}

func until(t *testing.T, what string, f func() bool) {
	t.Helper()
	for range 500 {
		if f() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no " + what)
}

func TestCommand(t *testing.T) {
	c, end := run(t, "echo out; echo err >&2; exit 3")
	if code := exit(t, end); code != 3 || c.Text(0) != "out\nerr" {
		t.Errorf("exit %d, %q", code, c.Text(0))
	}

	c, end = run(t, `read -p "Name: " n; read -s -p "Password: " p; echo; echo "$n/$p"`)
	until(t, "question", func() bool { return strings.Contains(c.Text(0), "Name:") })
	if c.Hidden() {
		t.Error("a name is hidden")
	}
	c.Type("me\r")
	until(t, "password", func() bool { return strings.Contains(c.Text(0), "Password:") && c.Hidden() })
	c.Type("secret\r")
	if code := exit(t, end); code != 0 || c.Text(0) != "Name: me\nPassword:\nme/secret" {
		t.Errorf("exit %d, %q", code, c.Text(0))
	}

	c, end = run(t, "echo go; sleep 60")
	until(t, "start", func() bool { return c.Text(0) == "go" })
	c.Interrupt()
	if code := exit(t, end); code == 0 {
		t.Error("interrupted, but exit 0")
	}

	// Something left in the background does not keep the command open.
	_, end = run(t, "sleep 60 & echo started")
	if code := exit(t, end); code != 0 {
		t.Errorf("with a background job: exit %d", code)
	}

	c, end = run(t, "trap '' HUP INT; echo stubborn; while :; do sleep 1; done")
	until(t, "start", func() bool { return c.Text(0) == "stubborn" })
	c.Hangup()
	exit(t, end)
}
