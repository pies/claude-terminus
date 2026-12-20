package ui

import (
	"strings"
	"testing"
	"time"

	"claude-terminus/internal/todo"
)

func TestFeedStatus(t *testing.T) {
	at := time.Date(2026, 12, 20, 9, 5, 0, 0, time.Local)
	for _, c := range []struct {
		at      time.Time
		looking bool
		failed  string
		want    string
	}{
		{at, true, "boom", "Looking…"}, // looking wins
		{at, false, todo.FeedNoSources, "No sources yet"},
		{at, false, todo.FeedAllOff, "All sources off"},
		{at, false, "no connector", "Failed: no connector"},
		{at, false, "", "Looked at 09:05"},
		{time.Time{}, false, "", "Not looked yet"},
	} {
		if got := feedStatus(c.at, c.looking, c.failed); got != c.want {
			t.Errorf("%v %v %q: %q, want %q", c.at, c.looking, c.failed, got, c.want)
		}
	}
}

func TestFeedSeenAndFind(t *testing.T) {
	seen := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	items := []todo.FeedItem{
		{Key: "a", Source: "Slack", Title: "Deploy tonight?", Who: "Marek", Got: seen.Add(-time.Hour)},
		{Key: "b", Source: "Email", Title: "Invoice", Detail: "December, from the bakery", Got: seen.Add(time.Minute)},
		{Key: "c", Source: "Jira", Title: "ABC-12 moved to review", Who: "Ann", Got: seen},
	}
	if n := unseenCount(items, seen); n != 1 {
		t.Errorf("unseen: %d (one at the very time seen is seen)", n)
	}
	if n := unseenCount(items, time.Time{}); n != 3 {
		t.Errorf("never looked: %d", n)
	}
	keys := func(items []todo.FeedItem) (out string) {
		for _, it := range items {
			out += it.Key
		}
		return out
	}
	for terms, want := range map[string]string{
		"":             "abc",
		"bakery":       "b", // in the details
		"marek":        "a", // who
		"jira":         "c", // the source
		"email bakery": "b", // all the terms
		"email marek":  "",
	} {
		if got := keys(findFeed(items, strings.Fields(terms))); got != want {
			t.Errorf("%q: %q, want %q", terms, got, want)
		}
	}
}
