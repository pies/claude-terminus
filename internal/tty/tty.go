// Package tty reads a terminal's settings, on Linux and macOS.
package tty

import "golang.org/x/sys/unix"

// Echoes says whether the terminal shows what is typed, and whether it is line by line
// (canonical); ok is false if they cannot be read.
func Echoes(fd int) (echo, canonical, ok bool) {
	t, err := unix.IoctlGetTermios(fd, getTermios)
	if err != nil {
		return false, false, false
	}
	return t.Lflag&unix.ECHO != 0, t.Lflag&unix.ICANON != 0, true
}
