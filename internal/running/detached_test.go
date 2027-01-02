package running

import (
	"testing"
	"time"
)

func TestOrigin(t *testing.T) {
	at := func(n int) time.Time { return time.Unix(int64(n), 0) }
	found := map[int]*Session{
		1: {Pid: 1, ID: "home", Cwd: "/home/me", start: "1", Since: at(1)},
		2: {Pid: 2, ID: "shop", Cwd: "/home/me/shop", start: "2", Since: at(2)},
		3: {Pid: 3, ID: "web", Cwd: "/home/me/shop/web", start: "3", Since: at(3)},
		4: {Pid: 4, ID: "shop2", Cwd: "/home/me/shop", start: "4", Since: at(4)},
		5: {Pid: 5, ID: "late", Cwd: "/home/me/shop", start: "90", Since: at(90)},
	}
	for _, c := range []struct {
		o    origin
		want string
	}{
		{origin{pid: 2, session: "shop"}, "shop"},
		{origin{pid: 77, session: "web"}, "web"}, // claude was started again
		{origin{pid: 2, session: "gone"}, ""},    // another one has its number
		{origin{folder: "/home/me/shop/web/js"}, "web"},
		{origin{folder: "/home/me/shop"}, "shop2"}, // the last one that was there
		{origin{folder: "/home/me/shopping"}, ""},
		{origin{folder: "/home/me"}, ""},
		{origin{}, ""},
	} {
		got := ""
		if s := c.o.of(&process{start: "50"}, found, "/home/me"); s != nil {
			got = s.ID
		}
		if got != c.want {
			t.Errorf("%+v: %q, want %q", c.o, got, c.want)
		}
	}
}

func TestTemporary(t *testing.T) {
	made := func(unit string) bool { return unit != "web.service" }
	for group, want := range map[string]bool{
		"0::/user.slice/app.slice/build.service\n": true,
		"0::/user.slice/app.slice/web.service\n":   false, // installed
		"0::/user.slice/app-x@1.service\n":         false,
		"0::/user.slice/app-gnome-x-12.scope\n":    false,
		"":                                         false,
	} {
		if temporary(group, made) != want {
			t.Errorf("%q", group)
		}
	}
}
