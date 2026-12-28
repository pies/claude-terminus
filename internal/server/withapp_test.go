package server

import (
	"testing"
	"time"
)

// The server ends once the app is gone, unless that says that it is to stay, or is soon back.
func TestWithApp(t *testing.T) {
	_, path, s := onNetwork(t)
	AppCommand = []string{"app"}
	t.Cleanup(func() { AppCommand = nil })
	ended := make(chan struct{}, 9)
	s.withApp.wait, s.withApp.end = 150*time.Millisecond, func() { ended <- struct{}{} }
	goesOn := func(why string) {
		t.Helper()
		select {
		case <-ended:
			t.Fatal("it ended: " + why)
		case <-time.After(400 * time.Millisecond):
		}
	}
	app := local(t, path)
	ask(t, app, Call{Do: "with-app", Now: true})
	goesOn("the app is there")
	app.Close()
	time.Sleep(30 * time.Millisecond)
	app = local(t, path)
	ask(t, app, Call{Do: "with-app", Now: true})
	goesOn("it is back")
	ask(t, app, Call{Do: "with-app"})
	app.Close()
	goesOn("it is installed")
	app = local(t, path)
	ask(t, app, Call{Do: "with-app", Now: true})
	local(t, path).Close() // a command in a terminal is no app
	goesOn("the app is still there")
	app.Close()
	select {
	case <-ended:
	case <-time.After(3 * time.Second):
		t.Error("the app is gone, and the server isn't")
	}
}
