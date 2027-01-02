package server

import (
	"net"
	"os"
	"testing"
)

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
