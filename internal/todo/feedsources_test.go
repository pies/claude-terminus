package todo

import (
	"errors"
	"slices"
	"testing"
	"time"
)

func feedKeys(c *Compiler) (out []string) {
	for _, it := range c.Feed() {
		out = append(out, it.Key)
	}
	slices.Sort(out)
	return out
}

var twoAccounts = []FeedServer{{Name: "claude.ai Slack", Status: "connected"}, {Name: "claude.ai Gmail", Status: "connected"}}

func TestSourcesOfAnyAccount(t *testing.T) {
	c := newTestCompiler(t)
	c.Project = "Shop"
	c.Account = func() string { return "Home" }
	if o := c.FeedOptions(); !o.Chosen || len(o.accounts()) != 0 {
		t.Fatalf("a new project reads %+v", o)
	}
	if _, _, failed, _ := c.FeedStatus(); failed != FeedAllOff {
		t.Errorf("it says %q", failed)
	}
	c.keepServers("Home", twoAccounts)
	c.keepServers("", twoAccounts)
	if o := c.FeedOptions(); len(o.accounts()) != 0 {
		t.Fatalf("it reads %+v once the sources are known", o)
	}
	o := c.FeedOptions()
	all, _ := c.FeedServers()
	o.Turn("", "claude_ai_Slack", true, all)
	o.Turn("Home", "claude_ai_Gmail", true, all)
	c.SetFeedOptions(o)
	o = c.FeedOptions()
	if !slices.Equal(o.accounts(), []string{"", "Home"}) || o.On("Home", "claude_ai_Slack") || o.On("", "claude_ai_Gmail") {
		t.Fatalf("%+v", o)
	}
	tools := []string{"mcp__claude_ai_Slack__slack_read_channel", "mcp__claude_ai_Gmail__search_threads"}
	if read, other, _ := feedTools(tools, "Home", o); !slices.Equal(read, tools[1:]) || !slices.Equal(other, tools[:1]) {
		t.Errorf("Home reads %q, not %q", read, other)
	}
	now := time.Now()
	c.store.addFeed([]FeedItem{{Key: "s", Source: "Slack", At: now}, {Key: "hs", Source: "Slack", Account: "Home", At: now},
		{Key: "hm", Source: "Gmail", Account: "Home", At: now}, {Key: "old", Source: "Slack", Account: unknownAccount, At: now}}, now)
	c.feed = nil
	if got := feedKeys(c); !slices.Equal(got, []string{"hm", "old", "s"}) {
		t.Errorf("shows %q", got)
	}
	o.Turn("", "claude_ai_Slack", false, all)
	c.SetFeedOptions(o)
	if got := feedKeys(c); !slices.Equal(got, []string{"hm"}) {
		t.Errorf("shows %q", got)
	}
}

func TestProjectListKeepsItsSources(t *testing.T) {
	account := "Home"
	c := newTestCompiler(t)
	c.Project = "Shop"
	c.Account = func() string { return account }
	c.store.setFeedState("servers", `[{"name":"claude.ai Slack","key":"claude_ai_Slack","status":"connected","kind":"chat"},{"name":"sentry","key":"sentry","status":"connected","kind":"other"}]`)
	c.store.setFeedState("options", `{"off":["sentry"],"slack_dms":true,"slack_mentions":false,"extra":"no bots"}`)
	c.settleSources()
	account = "Other" // the project's account changes: Inbox reads what it did
	o := c.FeedOptions()
	if !slices.Equal(o.Sources, []FeedSource{{"Home", "claude_ai_Slack"}}) || o.SlackMentions || o.Extra != "no bots" {
		t.Errorf("%+v", o)
	}
}

func TestMainListReadsItsAccount(t *testing.T) {
	c := newTestCompiler(t)
	c.Account = func() string { return "" }
	c.keepServers("", append([]FeedServer{{Name: "claude.ai Google Calendar", Status: "needs-auth"}}, twoAccounts...))
	c.keepServers("Home", twoAccounts)
	o := c.FeedOptions()
	if o.Chosen || !slices.Equal(o.accounts(), []string{""}) || !o.On("", "claude_ai_Slack") || o.On("Home", "claude_ai_Slack") {
		t.Fatalf("%+v", o)
	}
	all, _ := c.FeedServers()
	o.Turn("", "claude_ai_Slack", false, all)
	if !slices.Equal(o.Sources, []FeedSource{{"", "claude_ai_Gmail"}}) {
		t.Errorf("the first change makes it %+v", o)
	}
	other := "gone"
	o.Worker = &other
	c.SetFeedOptions(o)
	if c.Worker() != "" {
		t.Errorf("works with %q, which is gone", c.Worker())
	}
}

func TestReadsOfTwoAccounts(t *testing.T) {
	c := newTestCompiler(t)
	c.Account = func() string { return "" }
	first := time.Now().Add(-time.Hour).Truncate(time.Second)
	if !c.readAt("", first).Equal(first) || !c.readAt("Home", first).IsZero() {
		t.Error("the times before each account had its own")
	}
	c.keepReads([]accountRead{{account: "", items: []FeedItem{{Key: "a", Source: "Slack", At: first}}, sources: []string{"Slack"}},
		{account: "Home", err: errors.New("not logged in")}}, first)
	at, _, failed, _ := c.FeedStatus()
	if !at.IsZero() || failed != "Home: not logged in" || !slices.Equal(feedKeys(c), []string{"a"}) {
		t.Errorf("at %v, failed %q, %q", at, failed, feedKeys(c))
	}
	if !c.readAt("", time.Time{}).Equal(first) || !c.readAt("Home", time.Time{}).IsZero() {
		t.Error("the one that failed must start from where it was")
	}
	c.keepReads([]accountRead{{account: "Home", sources: []string{"Gmail"}}, {account: "x", err: errors.New(FeedNoSources)}}, first)
	if at, _, failed, sources := c.FeedStatus(); !at.Equal(first) || failed != "" || !slices.Equal(sources, []string{"Gmail"}) {
		t.Errorf("at %v, failed %q, %q", at, failed, sources)
	}
	if !c.readAt("", first).IsZero() {
		t.Error("an account that is read no more starts anew")
	}
}
