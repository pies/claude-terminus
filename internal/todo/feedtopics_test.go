package todo

import (
	"strings"
	"testing"
	"time"
)

func TestFeedTopics(t *testing.T) {
	c := newTestCompiler(t)
	now := time.Now().Truncate(time.Second)
	c.store.addFeed([]FeedItem{{Key: "a", Title: "Certificates?", Who: "Ann", Source: "Slack", Link: "https://x/a", At: now},
		{Key: "b", Title: "When do they expire?", Who: "Ann", Source: "Slack", At: now.Add(-time.Hour)},
		{Key: "c", Title: "Error in shop", Source: "Sentry", At: now.Add(-2 * time.Hour)}}, now)
	items := c.store.feedItems()
	topics, err := parseTopics("Here you go:\n"+`[{"topic":"Certificate expiry","summary":"Ann asks.","needs":true,"parts":[{"title":"Ann asks when they expire","items":[1,2]}]},
		{"topic":"Shop errors","summary":"One error.","needs":false,"parts":[{"title":"","items":[3,2,9,0]}]},{"topic":"Empty","parts":[{"items":[1]}]}]`, items)
	if err != nil || len(topics) != 2 || len(topics[1].parts[0].keys) != 1 {
		t.Fatalf("%v %+v", err, topics)
	}
	if err := c.store.keepTopics(topics, items); err != nil {
		t.Fatal(err)
	}
	f := c.Feed()
	if f[0].Topic != "Certificate expiry" || f[1].Part != "Ann asks when they expire" || !f[2].Sorted || !c.FeedTopics()["Certificate expiry"].Needs {
		t.Fatalf("%+v %+v", f, c.FeedTopics())
	}
	// The same again stays sorted; something later in the same thread is to be sorted again.
	c.store.addFeed([]FeedItem{{Key: "a", Title: "Certificates?", Who: "Ann", Source: "Slack", Link: "https://x/a", At: now}, {Key: "b", Title: "Hello?", Who: "Ann", Source: "Slack", At: now.Add(time.Minute)}}, now)
	f = c.store.feedItems()
	if f[0].Key != "b" || f[0].Sorted || f[0].Topic == "" || !f[1].Sorted {
		t.Fatalf("%+v", f)
	}
	m := sortMessage(f, c.store.feedTopics())
	if strings.Count(m, `"new":true`) != 1 || strings.Count(m, `"summary":"Ann asks."`) != 1 {
		t.Error(m)
	}
	// One task of the topic; its things go, and with the next answer, the topic.
	c.feed = nil
	c.AddFeedAll("Certificate expiry", "Ann asks.", []FeedItem{c.Feed()[1], c.Feed()[0]})
	top := Parse(c.Text())[0]
	if top.Text != "Certificate expiry | Ann asks." || len(c.Feed()) != 1 {
		t.Errorf("%q %+v", top.Text, c.Feed())
	}
	if o := c.Origins()[top.ID]; o.Link != "https://x/a" || o.Via != "Slack" {
		t.Errorf("%+v", o)
	}
	c.store.keepTopics(topics[1:], nil)
	if n := len(c.store.feedTopics()); n != 1 {
		t.Errorf("%d topics", n)
	}
	for _, bad := range []string{"nothing", "[]", `[{"topic":"x","parts":[{"items":[7]}]}]`} {
		if _, err := parseTopics(bad, items); err == nil {
			t.Error("taken:", bad)
		}
	}
}
