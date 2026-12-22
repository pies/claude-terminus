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

func TestFeedCards(t *testing.T) {
	at := time.Date(2026, 12, 20, 9, 5, 0, 0, time.Local)
	items := []todo.FeedItem{
		{Key: "1", Topic: "Certificates", Part: "Ann asks", Who: "Ann", Source: "Slack", At: at},
		{Key: "2"},
		{Key: "3", Topic: "Errors", Source: "Sentry"},
		{Key: "4", Topic: "Certificates"},
		{Key: "5", Topic: "Certificates", Part: "Ann asks", Who: "Ann", Source: "Email", At: at.Add(-time.Hour)},
		{Key: "6", Topic: "Errors"},
		{Key: "7", Topic: "gone"},
	}
	cards, loose := feedCards(items, map[string]todo.FeedTopic{"Certificates": {Name: "Certificates"}, "Errors": {Name: "Errors"}})
	if len(loose) != 2 || len(cards) != 2 || cards[0].Name != "Certificates" || len(cards[0].items) != 3 {
		t.Fatalf("%+v %+v", cards, loose)
	}
	if p := cards[0].parts; len(p) != 2 || len(p[0].items) != 2 || p[1].items[0].Key != "4" {
		t.Errorf("%+v", p)
	}
	if len(cards[1].parts) != 2 { // things without a part don't go together
		t.Errorf("%+v", cards[1].parts)
	}
	if m := feedMeta(cards[0].items); m != "Ann · Slack, Email · "+when(at) {
		t.Error(m)
	}
}
