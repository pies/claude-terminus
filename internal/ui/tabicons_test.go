package ui

import (
	"testing"

	"claude-terminus/internal/claude"
)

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
