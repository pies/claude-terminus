// Terminus-server runs Claude sessions without a window, for the apps that connect to it.
package main

import (
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"claude-terminus/internal/server"
)

func main() {
	l, err := server.ListenLocal(server.Socket())
	if err != nil {
		slog.Error("the server did not start", "error", err)
		os.Exit(1)
	}
	s := server.New()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-stop
		l.Close()
	}()
	slog.Info("the server runs", "socket", server.Socket())
	if err := s.Serve(l); err != nil {
		slog.Error("the server stopped", "error", err)
	}
	s.Close()
}
