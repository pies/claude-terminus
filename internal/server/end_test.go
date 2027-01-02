package server

import (
	"net"
	"os"
	"testing"
)

func TestSameCode(t *testing.T) {
	_, path := setUp(t)
	was := code
	defer func() { code = was }()
	code = ""
	if local(t, path).SameCode() {
		t.Error("the same, though neither says what it is")
	}
	code = "1-2"
	k := local(t, path)
	if !k.SameCode() {
		t.Error("not the same")
	}
	if code = "3-4"; k.SameCode() {
		t.Error("the same as a later one")
	}
}

func TestEnd(t *testing.T) {
	_, path := setUp(t)
	c, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	raw, _ := c.(*net.UnixConn).SyscallConn()
	raw.Control(func(fd uintptr) {
		if pid, err := peer(int(fd)); err != nil || pid != os.Getpid() {
			t.Errorf("%d, %v", pid, err)
		}
	})
	if err := (&Client{c: c}).End(); err == nil { // this server is the test itself
		t.Error("it would end its own process")
	}
}
