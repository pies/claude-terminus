package todo

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestFeedTools(t *testing.T) {
	tools := []string{"Bash", "mcp__claude_ai_Gmail__search_threads", "mcp__claude_ai_Gmail__get_thread", "mcp__claude_ai_Gmail__send_message",
		"mcp__claude_ai_Gmail__create_draft", "mcp__claude_ai_Slack__slack_read_channel", "mcp__claude_ai_Slack__slack_send_message",
		"mcp__claude_ai_Slack__slack_search_public_and_private", "mcp__claude_ai_Atlassian_MCP__listJiraIssueComments",
		"mcp__claude_ai_Atlassian_MCP__addCommentToJiraIssue", "mcp__claude_ai_Atlassian_MCP__transitionJiraIssue",
		"mcp__claude_ai_Atlassian_MCP__authenticate", "mcp__datagrip__read_file", "mcp__claude_ai_Claude_Docs__read"}
	read, other, sources := feedTools(tools, "", DefaultFeedOptions())
	want := []string{"mcp__claude_ai_Gmail__search_threads", "mcp__claude_ai_Gmail__get_thread", "mcp__claude_ai_Slack__slack_read_channel",
		"mcp__claude_ai_Slack__slack_search_public_and_private", "mcp__claude_ai_Atlassian_MCP__listJiraIssueComments"}
	if !slices.Equal(read, want) {
		t.Errorf("read: %q", read)
	}
	for _, w := range []string{"mcp__claude_ai_Gmail__send_message", "mcp__claude_ai_Slack__slack_send_message", "mcp__claude_ai_Atlassian_MCP__addCommentToJiraIssue", "mcp__claude_ai_Atlassian_MCP__authenticate"} {
		if !slices.Contains(other, w) {
			t.Errorf("%s is not kept out", w)
		}
	}
	if !slices.Equal(sources, []string{"Gmail", "Slack", "Atlassian_MCP"}) {
		t.Errorf("sources: %q", sources)
	}
}

func TestParseFeed(t *testing.T) {
	items, err := parseFeed("Here:\n[{\"key\":\"ABC-1\",\"source\":\"Jira\",\"title\":\"Fix it\",\"who\":\"Ann\",\"at\":\"2026-12-18T10:00:00Z\"},{\"title\":\"\"},{\"source\":\"Slack\",\"title\":\"Ping\",\"link\":\"https://x/1\"}]")
	if err != nil || len(items) != 2 {
		t.Fatalf("%v %+v", err, items)
	}
	if items[0].Key != "ABC-1" || !items[0].At.Equal(time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)) || items[1].Key != "https://x/1" {
		t.Errorf("%+v", items)
	}
	if _, err := parseFeed("nothing"); err == nil {
		t.Error("no error without a list")
	}
}

func TestFeedStore(t *testing.T) {
	c := newTestCompiler(t)
	now := time.Now()
	if err := c.store.addFeed([]FeedItem{{Key: "a", Title: "A", At: now}, {Key: "b", Title: "B", Detail: "do it", Who: "Ann", Source: "Slack", At: now.Add(-time.Hour)}}, now); err != nil {
		t.Fatal(err)
	}
	if f := c.Feed(); len(f) != 2 || f[0].Key != "a" {
		t.Fatalf("%+v", f)
	}
	c.AddFeed(c.Feed()[1])
	if f := c.Feed(); len(f) != 1 || f[0].Key != "a" {
		t.Fatalf("after add: %+v", f)
	}
	if top := Parse(c.Text())[0]; top.Text != "B | do it" || c.Origins()[top.ID].Label() != "from Ann via Slack" {
		t.Errorf("the task: %q %+v", top.Text, c.Origins()[top.ID])
	}
	if f := c.Feed(); f[0].Got.Unix() != now.Unix() || !c.FeedSeen().Before(f[0].Got) {
		t.Errorf("unseen: got %v, seen %v", f[0].Got, c.FeedSeen())
	}
	c.SeeFeed()
	if f := c.Feed(); c.FeedSeen().Before(f[0].Got) {
		t.Errorf("seen: got %v, seen %v", f[0].Got, c.FeedSeen())
	}
	c.store.addFeed([]FeedItem{{Key: "b", Title: "B again", At: now}}, now) // seen again: stays added
	c.DismissFeed("")
	if f := c.Feed(); len(f) != 0 {
		t.Fatalf("after dismiss: %+v", f)
	}
}

func newTestCompiler(t *testing.T) *Compiler {
	c, _, _ := testList(t, "- Shop\n  - Release the shop\n")
	return c
}

func TestFeedStar(t *testing.T) {
	c := newTestCompiler(t)
	now := time.Now()
	c.store.addFeed([]FeedItem{{Key: "new", Title: "New", At: now}, {Key: "old", Title: "Old", At: now.Add(-time.Hour)}}, now)
	c.StarFeed(true, "old")
	if f := c.Feed(); len(f) != 2 || f[0].Key != "old" || !f[0].Star {
		t.Fatalf("the starred one is not on top: %+v", f)
	}
	c.DismissFeed("")
	if f := c.Feed(); len(f) != 1 || f[0].Key != "old" {
		t.Fatalf("Dismiss All took the starred one: %+v", f)
	}
	c.DismissFeed("old") // one by one, it goes
	if f := c.Feed(); len(f) != 0 {
		t.Fatalf("%+v", f)
	}
}

func TestFeedOfSourcesThatAreOff(t *testing.T) {
	c := newTestCompiler(t)
	now := time.Now()
	c.store.addFeed([]FeedItem{{Key: "s", Source: "Slack", At: now}, {Key: "e", Source: "Sentry", At: now}, {Key: "m", Source: "Email", At: now}, {Key: "x", Source: "Elsewhere", At: now}, {Key: "star", Source: "Slack", At: now}}, now)
	c.StarFeed(true, "star")
	c.keepServers("", []FeedServer{{Name: "plugin:slack:slack", Status: "connected"}, {Name: "sentry", Status: "needs-auth"}, {Name: "claude.ai Gmail", Status: "connected"}})
	has := func(want string) {
		t.Helper()
		got := ""
		for _, it := range c.Feed() {
			got += it.Key + " "
		}
		for _, k := range strings.Fields(want) {
			if !strings.Contains(" "+got, " "+k+" ") {
				t.Errorf("%q is missing in %q", k, got)
			}
		}
		if len(strings.Fields(got)) != len(strings.Fields(want)) {
			t.Errorf("%q, want %q", got, want)
		}
	}
	has("star s e m x")
	o := c.FeedOptions()
	o.Off = []string{"plugin_slack_slack"}
	c.SetFeedOptions(o)
	has("star e m x")
	o.Off = []string{"plugin_slack_slack", "sentry", "claude_ai_Gmail"}
	c.SetFeedOptions(o)
	has("star") // also what nobody knows the source of
	o.Off = nil
	c.SetFeedOptions(o)
	has("star s e m x") // nothing was lost
}

func TestFeedArchive(t *testing.T) {
	c := newTestCompiler(t)
	now := time.Now()
	c.store.addFeed([]FeedItem{{Key: "a", Title: "A", At: now}, {Key: "b", Title: "B", At: now}, {Key: "s", Title: "S", At: now}}, now)
	c.StarFeed(true, "s")
	c.DismissFeed("a")
	c.AddFeed(FeedItem{Key: "b", Title: "B"})
	c.DismissFeed("") // all but the starred
	var n int
	c.store.db.QueryRow(`SELECT COUNT(*) FROM feed_archive`).Scan(&n)
	var how string
	c.store.db.QueryRow(`SELECT how FROM feed_archive WHERE key = 'b'`).Scan(&how)
	if n != 2 || how != "task" {
		t.Fatalf("archive: %d, b %q", n, how)
	}
	c.store.addFeed([]FeedItem{{Key: "a", Title: "A again", At: now}}, now) // found again: stays archived
	if f := c.Feed(); len(f) != 1 || f[0].Key != "s" {
		t.Fatalf("%+v", f)
	}
}

func TestFeedOptions(t *testing.T) {
	o := DefaultFeedOptions()
	o.Off = []string{"claude_ai_Gmail"}
	o.SlackDMs, o.SlackMentions = false, false
	read, _, _ := feedTools([]string{"mcp__claude_ai_Gmail__search_threads", "mcp__claude_ai_Slack__slack_read_channel", "mcp__claude_ai_Atlassian__getJiraIssue"}, "", o)
	if !slices.Equal(read, []string{"mcp__claude_ai_Atlassian__getJiraIssue"}) {
		t.Errorf("%q", read)
	}
	p := o.prompt(kindsOf(read))
	if strings.Contains(p, "Mail:") || strings.Contains(p, "direct messages") || !strings.Contains(p, "issues given") {
		t.Errorf("%s", p)
	}
	o.Extra = "leave out bots"
	if !strings.Contains(o.prompt(nil), `"leave out bots"`) {
		t.Error("no extra")
	}
	c := newTestCompiler(t)
	c.SetFeedOptions(o)
	if got := c.FeedOptions(); !slices.Equal(got.Off, o.Off) || got.Extra != o.Extra || got.SlackDMs {
		t.Errorf("%+v", got)
	}
	servers := sourceServers([]FeedServer{{Name: "claude.ai Slack", Status: "connected"}, {Name: "claude.ai Atlassian MCP", Status: "connected"},
		{Name: "claude.ai Google Calendar", Status: "needs-auth"}, {Name: "datagrip", Status: "connected"}})
	if len(servers) != 3 || servers[1].Key != "claude_ai_Atlassian_MCP" || servers[1].Kind != "jira" || servers[2].Kind != "calendar" {
		t.Errorf("%+v", servers)
	}
}

func TestFeedRhythm(t *testing.T) {
	c := newTestCompiler(t)
	mon10 := time.Date(2026, 12, 14, 10, 20, 0, 0, time.Local) // a Monday
	var items []FeedItem
	for i := range 4 {
		items = append(items, FeedItem{Key: fmt.Sprint("m", i), Title: "M", At: mon10.Add(time.Duration(i) * time.Minute)})
	}
	items = append(items, FeedItem{Key: "t", Title: "T", At: mon10.Add(24 * time.Hour)}) // Tuesday 10:20
	c.store.addFeed(items, mon10)
	c.store.addFeed(items[:1], mon10) // seen again: not counted again
	counts, weeks := c.store.feedStats(mon10.Add(time.Hour))
	if counts[1][10] != 4 || counts[2][10] != 1 || weeks != 1 {
		t.Fatalf("counts %v %v, weeks %v", counts[1][10], counts[2][10], weeks)
	}
	if got := feedInterval(counts, weeks, mon10); got != 5*time.Minute {
		t.Errorf("Monday 10: %v", got)
	}
	if got := feedInterval(counts, weeks, mon10.Add(24*time.Hour)); got != 10*time.Minute {
		t.Errorf("Tuesday 10: %v", got)
	}
	if got := feedInterval(counts, weeks, mon10.Add(3*time.Hour)); got != 15*time.Minute {
		t.Errorf("Monday 13: %v", got)
	}
	if _, busy := c.feedRhythm(mon10.Add(time.Hour)); len(busy) != 2 || busy[0] != "Mon 10:00" {
		t.Errorf("busy %v", busy)
	}
	// Made from the archive the first time.
	c2 := newTestCompiler(t)
	c2.store.addFeed(items[:1], mon10)
	c2.store.db.Exec(`DELETE FROM feed_stats; DELETE FROM feed_state WHERE k = 'stats_since'`)
	c2.DismissFeed("")
	if counts, _ := c2.store.feedStats(mon10); counts[1][10] != 1 {
		t.Errorf("from the archive: %v", counts[1][10])
	}
}
