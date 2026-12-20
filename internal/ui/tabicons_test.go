package ui

import (
	"reflect"
	"testing"

	"claude-terminus/internal/claude"
)

func TestParseIcons(t *testing.T) {
	answer := "1 🦊\n2. 🛒\n3) 🏳️‍🌈\n4 a fox\n5 👍🏽\n9 🐙\nSure! Here they are:\n6 ❤️\n"
	got := parseIcons(answer, 6)
	want := map[int]string{1: "🦊", 2: "🛒", 3: "🏳️‍🌈", 5: "👍🏽", 6: "❤️"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%v", got)
	}
	for s, ok := range map[string]bool{"🦊": true, "⭐": true, "1️⃣": false, "x": false, "🦊x": false, "": false, "★": true, "🇵🇱": true} {
		if isEmoji(s) != ok {
			t.Errorf("isEmoji(%q) = %v", s, !ok)
		}
	}
	if m := iconMessage([]string{"1. Fix totals (folder shop)"}, nil); m != "Tabs:\n1. Fix totals (folder shop)\n\nIcons already used: (none)\n" {
		t.Errorf("%q", m)
	}
}

func TestWantsIcon(t *testing.T) {
	tab := func(title, icon string) *Conversation {
		return &Conversation{S: &claude.Session{ID: "s1", Title: title}, icon: icon}
	}
	defer func(was bool) { autoTabIcons = was }(autoTabIcons)
	autoTabIcons = false
	c := tab("Fix totals", "")
	if wantsIcon(c) {
		t.Error("not asked for")
	}
	c.autoIcon = true
	if !wantsIcon(c) {
		t.Error("Choose Automatically")
	}
	c.iconSession = "s1"
	if wantsIcon(c) {
		t.Error("chosen for this conversation already")
	}
	c.S.ID = "s2" // after /clear
	if !wantsIcon(c) {
		t.Error("again after /clear")
	}
	autoTabIcons = true
	if !wantsIcon(tab("Fix totals", "")) || wantsIcon(tab("Fix totals", "🛒")) || wantsIcon(tab("", "")) {
		t.Error("Preferences: tabs with a title and no icon")
	}
	none := tab("Fix totals", "")
	none.noIcon = true
	if wantsIcon(none) {
		t.Error("the user wants none")
	}
	gone := tab("Fix totals", "")
	gone.closed = true
	if wantsIcon(gone) {
		t.Error("closed")
	}
}
