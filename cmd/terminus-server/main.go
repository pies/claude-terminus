// Terminus-server runs Claude sessions without a window, for the apps that connect to it. On a
// computer with the desktop app, "claude-terminus serve" is the same.
package main

import (
	"os"

	"claude-terminus/internal/server"
)

func main() { os.Exit(server.Run()) }
