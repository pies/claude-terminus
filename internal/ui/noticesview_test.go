package ui

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"terminus/internal/server"
)

func TestToldNow(t *testing.T) {
	at := func(m int) time.Time { return time.Date(2026, 1, 1, 9, m, 0, 0, time.UTC) }
	a := &App{computers: []*computer{{}, {}}}
	attic, cellar := a.computers[0], a.computers[1]
	attic.Name, cellar.Name = "attic", "cellar"
	attic.link.way, cellar.link.way = []string{"a"}, []string{"c"}
	a.link.notices = []server.Notice{{ID: "event/l/1", At: at(1)}, {ID: "attic/session/2", Computer: "attic", At: at(3)}, {ID: "cellar/session/3", Computer: "cellar", At: at(4)}}
	attic.link.notices = []server.Notice{{ID: "session/2", At: at(3)}, {ID: "x/session/9", Computer: "x", At: at(5)}} // cellar isn't connected
	var got []string
	for _, n := range a.toldNow() {
		got = append(got, n.ID+" "+n.Computer+" "+strings.Join(n.link.way, ""))
	}
	if want := []string{"cellar/session/3 cellar ", "session/2 attic a", "event/l/1  "}; !reflect.DeepEqual(got, want) {
		t.Errorf("%q", got)
	}
}

func TestSavedNotifications(t *testing.T) {
	// [('org.example.Mail', [('new', <{'title': <'Hi'>}>)]), ('local.pies.Terminus', [('event/l/1', …), ('s2', …)])]
	const data = "org.example.Mail\x00\x00\x00\x00\x00\x00\x00\x00new\x00\x00\x00\x00\x00title\x00\x00\x00Hi\x00\x00s\x06\x0e\x00a{sv}\x04\x1e\x11local.pies.Terminus\x00\x00\x00\x00\x00event/l/1\x00\x00\x00\x00\x00\x00\x00title\x00\x00\x00One\x00\x00s\x06\x0f\x00a{sv}\x0a\x00s2\x00\x00\x00\x00\x00\x00title\x00\x00\x00Two\x00\x00s\x06\x0f\x00a{sv}\x03'G\x148\x9a"
	got := savedNotifications([]byte(data))
	if want := map[string][]string{"org.example.Mail": {"new"}, "local.pies.Terminus": {"event/l/1", "s2"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("%q", got)
	}
	if got := savedNotifications([]byte("not one at all")); len(got["local.pies.Terminus"]) != 0 {
		t.Errorf("%q", got)
	}
	if got := savedNotifications(nil); got != nil {
		t.Errorf("%q", got)
	}
}
