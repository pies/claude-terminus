package todo

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestFeedTools(t *testing.T) {
	tools := []string{"Bash", "mcp__claude_ai_Gmail__search_threads", "mcp__claude_ai_Gmail__get_thread", "mcp__claude_ai_Gmail__send_message",
		"mcp__claude_ai_Gmail__create_draft", "mcp__claude_ai_Slack__slack_read_channel", "mcp__claude_ai_Slack__slack_send_message",
		"mcp__claude_ai_Slack__slack_search_public_and_private", "mcp__claude_ai_Atlassian_MCP__listJiraIssueComments",
		"mcp__claude_ai_Atlassian_MCP__addCommentToJiraIssue", "mcp__claude_ai_Atlassian_MCP__transitionJiraIssue",
		"mcp__claude_ai_Atlassian_MCP__authenticate", "mcp__datagrip__read_file", "mcp__claude_ai_Claude_Docs__read"}
	read, other, sources := feedTools(tools)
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
	c.store.addFeed([]FeedItem{{Key: "b", Title: "B again", At: now}}, now) // seen again: stays added
	c.DismissFeed("")
	if f := c.Feed(); len(f) != 0 {
		t.Fatalf("after dismiss: %+v", f)
	}
}

func newTestCompiler(t *testing.T) *Compiler {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	target := filepath.Join(dir, "notes-claude.md")
	os.WriteFile(target, []byte("- Shop\n  - Release the shop\n"), 0o644)
	c := NewCompiler(&Config{Target: target})
	c.Changed, c.Post, c.After = func() {}, func(f func()) { f() }, func(time.Duration, func()) {}
	return c
}
