package server

import (
	"errors"
	"reflect"
	"testing"
)

func TestParseIcons(t *testing.T) {
	answer := "1 🦊\n2. 🛒\n3) 🏳️‍🌈\n4 a fox\n5 👍🏽\n9 🐙\nSure! Here they are:\n6 ❤️\n"
	got := parseIcons(answer, 6)
	want := map[int]string{0: "🦊", 1: "🛒", 2: "🏳️‍🌈", 4: "👍🏽", 5: "❤️"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%v", got)
	}
	for s, ok := range map[string]bool{"🦊": true, "⭐": true, "1️⃣": false, "x": false, "🦊x": false, "": false, "★": true, "🇵🇱": true} {
		if isEmoji(s) != ok {
			t.Errorf("isEmoji(%q) = %v", s, !ok)
		}
	}
	if m := iconMessage([]IconFor{{"Fix totals", "/home/me/shop"}}, nil); m != "Tabs:\n1. Fix totals (folder shop)\n\nIcons already used: (none)\n" {
		t.Errorf("%q", m)
	}
}

// Claude chooses the icon in the server, once per conversation, and every client gets it.
func TestIcons(t *testing.T) {
	_, path, s := onNetwork(t)
	asked := 0
	var err error
	s.icons.ask = func(account string, tabs []IconFor, taken []string) (map[int]string, error) {
		asked++
		if len(tabs) != 1 || tabs[0].Title != "Fix totals" {
			t.Errorf("%v", tabs)
		}
		if err != nil {
			return nil, err
		}
		if len(taken) > 0 && taken[0] == "🦊" {
			return map[int]string{0: "🛒"}, nil
		}
		return map[int]string{0: "🦊"}, nil
	}
	app := local(t, path)
	if !app.Icons {
		t.Error("the server doesn't say that it has icons")
	}
	const one, two = "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"
	ask(t, app, Call{Do: "open", Open: &Open{ID: one, Title: "Fix totals", Icon: &Icon{Auto: true}, Setup: Setup{Cwd: "/"}}})
	ask(t, app, Call{Do: "open", Open: &Open{ID: two, Title: "Mine", Setup: Setup{Cwd: "/"}}})
	icon := func(key string) string {
		for _, st := range s.states() {
			if st.Key == key && st.Icon != nil {
				return st.Icon.Icon
			}
		}
		return ""
	}
	err = errors.New("offline")
	if wait := s.chooseIcons(); wait != IconRetry || icon(one) != "" {
		t.Error(wait, icon(one))
	}
	err = nil
	if wait := s.chooseIcons(); wait <= 0 || asked != 1 {
		t.Error("asked again at once", asked)
	}
	ask(t, app, Call{Do: "icon", Key: two, Icon: &Icon{Icon: "🐙"}}) // the user is at it: no waiting
	s.chooseIcons()
	s.chooseIcons()
	if icon(one) != "🦊" || icon(two) != "🐙" || asked != 2 {
		t.Error(icon(one), icon(two), asked)
	}
	h := s.find(one)
	h.mu.Lock()
	h.s.ID = "33333333-3333-4333-8333-333333333333" // after /clear
	h.mu.Unlock()
	ask(t, app, Call{Do: "icon", Key: two, Icon: &Icon{None: true}})
	s.chooseIcons()
	s.chooseIcons()
	if icon(one) != "🛒" || icon(two) != "" || asked != 3 {
		t.Error(icon(one), icon(two), asked)
	}
	if _, err := app.Call(Call{Do: "icon", Key: two}); err == nil {
		t.Error("an icon call without one")
	}

	// They are kept, and what a client has from before doesn't count then.
	again := newIconStore()
	if i := again.of(h.s.ID); i == nil || i.Icon != "🛒" || !again.of(two).None || again.of("x") != nil {
		t.Errorf("%+v", i)
	}
	ask(t, app, Call{Do: "close", Key: two})
	ask(t, app, Call{Do: "open", Open: &Open{ID: two, Title: "Mine", Icon: &Icon{Icon: "🐢"}, Setup: Setup{Cwd: "/"}}})
	if icon(two) != "" {
		t.Error("an old icon came back", icon(two))
	}
}
