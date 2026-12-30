package todo

import (
	"bufio"
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"terminus/internal/claude"
)

// The feed: what is new for the user in their mail, chat, Jira and the like. A Claude session
// without the app's tools (Haiku, every quarter of an hour) reads them through the MCP servers
// of the account, only reading, and gives the new things; they show under the list until the
// user adds one as a task or archives it; both go to the archive, which is kept.

const (
	feedEvery   = 15 * time.Minute // at the latest; more often at the times things come (feedInterval)
	feedFirst   = 24 * time.Hour   // how far back the first look goes
	feedKeep    = 14 * 24 * time.Hour
	feedTimeout = 6 * time.Minute
	feedModel   = "haiku"
)

// FeedItem is one new thing in a source.
type FeedItem struct {
	Key     string    `json:"key"`    // stable: the Jira key, the message's link, the thread's ID
	Source  string    `json:"source"` // Email, Slack, Jira, …
	Title   string    `json:"title"`
	Detail  string    `json:"detail"`
	Who     string    `json:"who"`
	Link    string    `json:"link"`
	At      time.Time `json:"at"`
	Star    bool      `json:"star"` // the user marked it important
	Got     time.Time `json:"-"`    // when the feed found it
	Topic   string    `json:"-"`    // the matter it belongs to (FeedTopic); "" if not sorted
	Part    string    `json:"-"`    // what it and others in the topic come to; "" if it stands alone
	Sorted  bool      `json:"-"`    // it was put into a topic as it is now
	Account string    `json:"-"`    // the Claude account whose source it came from; unknownAccount for old ones
}

const feedSchema = `
CREATE TABLE IF NOT EXISTS feed (
	key    TEXT PRIMARY KEY,
	source TEXT NOT NULL DEFAULT '',
	title  TEXT NOT NULL DEFAULT '',
	detail TEXT NOT NULL DEFAULT '',
	who    TEXT NOT NULL DEFAULT '',
	link   TEXT NOT NULL DEFAULT '',
	at     INTEGER NOT NULL DEFAULT 0, -- when it happened, Unix seconds
	got    INTEGER NOT NULL DEFAULT 0, -- when the feed found it
	gone   INTEGER NOT NULL DEFAULT 0, -- (before feed_archive: 1 archived, 2 added as a task)
	star   INTEGER NOT NULL DEFAULT 0, -- 1: the user marked it important
	topic  TEXT NOT NULL DEFAULT '',   -- the matter it belongs to (feed_topics)
	part   TEXT NOT NULL DEFAULT '',   -- what it and others in the topic come to
	sorted INTEGER NOT NULL DEFAULT 0, -- 1: it was put into a topic as it is now
	account TEXT NOT NULL DEFAULT '?'  -- the Claude account whose source it came from
);
-- When new things come: how many happened at each hour of each day of the week (local time).
CREATE TABLE IF NOT EXISTS feed_stats (
	day  INTEGER NOT NULL, -- 0 Sunday … 6 Saturday
	hour INTEGER NOT NULL, -- 0 … 23
	n    INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (day, hour)
);
-- What the user archived, or added as a task: kept, and never shown again.
CREATE TABLE IF NOT EXISTS feed_archive (
	key      TEXT PRIMARY KEY,
	source   TEXT NOT NULL DEFAULT '',
	title    TEXT NOT NULL DEFAULT '',
	detail   TEXT NOT NULL DEFAULT '',
	who      TEXT NOT NULL DEFAULT '',
	link     TEXT NOT NULL DEFAULT '',
	at       INTEGER NOT NULL DEFAULT 0,
	got      INTEGER NOT NULL DEFAULT 0,
	star     INTEGER NOT NULL DEFAULT 0,
	how      TEXT NOT NULL DEFAULT '',     -- archived, or task (added as one)
	archived INTEGER NOT NULL DEFAULT 0    -- when, Unix seconds
);
CREATE TABLE IF NOT EXISTS feed_state (k TEXT PRIMARY KEY, v TEXT NOT NULL);`

func (s *store) feedItems() (out []FeedItem) {
	rows, err := s.db.Query(`SELECT key, source, title, detail, who, link, at, star, got, topic, part, sorted, account FROM feed WHERE gone = 0 ORDER BY star DESC, at DESC, got DESC LIMIT 100`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	for rows.Next() {
		var f FeedItem
		var at, got int64
		if rows.Scan(&f.Key, &f.Source, &f.Title, &f.Detail, &f.Who, &f.Link, &at, &f.Star, &got, &f.Topic, &f.Part, &f.Sorted, &f.Account) == nil {
			f.At, f.Got = time.Unix(at, 0), time.Unix(got, 0)
			out = append(out, f)
		}
	}
	return out
}

// addFeed keeps new things; one it has already keeps what the user did with it.
func (s *store) addFeed(items []FeedItem, now time.Time) error {
	s.statsSince(now) // made from what there was, before these are counted
	for _, f := range items {
		var archived int
		if s.db.QueryRow(`SELECT 1 FROM feed_archive WHERE key = ?`, f.Key).Scan(&archived); archived == 1 {
			continue // the user dealt with it
		}
		var known int
		s.db.QueryRow(`SELECT 1 FROM feed WHERE key = ?`, f.Key).Scan(&known)
		if known == 0 && !f.At.IsZero() && f.At.Unix() > 0 {
			s.countFeed(f.At)
		}
		_, err := s.db.Exec(`INSERT INTO feed (key, source, title, detail, who, link, at, got, account) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(key) DO UPDATE SET title = excluded.title, detail = excluded.detail, who = excluded.who, link = excluded.link, account = excluded.account,
			sorted = CASE WHEN excluded.at > at THEN 0 ELSE sorted END, at = MAX(at, excluded.at)`,
			f.Key, f.Source, f.Title, f.Detail, f.Who, f.Link, f.At.Unix(), now.Unix(), f.Account)
		if err != nil {
			return err
		}
	}
	_, err := s.db.Exec(`DELETE FROM feed WHERE got < ? AND star = 0`, now.Add(-feedKeep).Unix())
	return err
}

// countFeed adds a new thing to the statistics of when things come.
func (s *store) countFeed(at time.Time) {
	at = at.Local()
	s.db.Exec(`INSERT INTO feed_stats (day, hour, n) VALUES (?, ?, 1) ON CONFLICT(day, hour) DO UPDATE SET n = n + 1`,
		int(at.Weekday()), at.Hour())
}

// statsSince is when the statistics begin. The first time, they are made from what the feed
// and its archive have.
func (s *store) statsSince(now time.Time) int64 {
	since, _ := strconv.ParseInt(s.feedState("stats_since"), 10, 64)
	if since == 0 {
		var first sql.NullInt64
		s.db.QueryRow(`SELECT MIN(at) FROM (SELECT at FROM feed WHERE at > 0 UNION ALL SELECT at FROM feed_archive WHERE at > 0)`).Scan(&first)
		rows, err := s.db.Query(`SELECT at FROM feed WHERE at > 0 UNION ALL SELECT at FROM feed_archive WHERE at > 0`)
		if err == nil {
			var ats []int64
			for rows.Next() {
				var at int64
				if rows.Scan(&at) == nil {
					ats = append(ats, at)
				}
			}
			rows.Close()
			for _, at := range ats {
				s.countFeed(time.Unix(at, 0))
			}
		}
		since = cmp.Or(first.Int64, now.Unix())
		s.setFeedState("stats_since", strconv.FormatInt(since, 10))
	}
	return since
}

// feedStats are the counts of when things came, [day][hour], and over how many weeks.
func (s *store) feedStats(now time.Time) (counts [7][24]int, weeks float64) {
	since := s.statsSince(now)
	rows, err := s.db.Query(`SELECT day, hour, n FROM feed_stats`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var d, h, n int
			if rows.Scan(&d, &h, &n) == nil && d >= 0 && d < 7 && h >= 0 && h < 24 {
				counts[d][h] = n
			}
		}
	}
	return counts, max(1, now.Sub(time.Unix(since, 0)).Hours()/(7*24))
}

// feedInterval is how long to wait between looks at this time: every 15 minutes at most, and
// more often at the hours of the week when new things usually come.
func feedInterval(counts [7][24]int, weeks float64, at time.Time) time.Duration {
	at = at.Local()
	perHour := float64(counts[at.Weekday()][at.Hour()]) / weeks
	switch {
	case perHour >= 2:
		return 5 * time.Minute
	case perHour >= 0.5:
		return 10 * time.Minute
	}
	return feedEvery
}

// FeedRhythm is how often the feed looks now, and the busiest hours of the week, the busiest first.
func (t *Compiler) FeedRhythm() (every time.Duration, busy []string) {
	return t.feedRhythm(time.Now())
}

func (t *Compiler) feedRhythm(now time.Time) (every time.Duration, busy []string) {
	if t.store == nil {
		return feedEvery, nil
	}
	counts, weeks := t.store.feedStats(now)
	type slot struct{ d, h, n int }
	var slots []slot
	for d := range 7 {
		for h := range 24 {
			if feedInterval(counts, weeks, time.Date(2026, 1, 4+d, h, 0, 0, 0, time.Local)) < feedEvery { // 4 Jan 2026: a Sunday
				slots = append(slots, slot{d, h, counts[d][h]})
			}
		}
	}
	slices.SortFunc(slots, func(a, b slot) int { return b.n - a.n })
	for _, s := range slots {
		busy = append(busy, fmt.Sprintf("%s %d:00", time.Weekday(s.d).String()[:3], s.h))
	}
	return feedInterval(counts, weeks, now), busy
}

// archiveFeed moves it to the archive; an empty key: all but the starred. How: archived or task.
func (s *store) archiveFeed(key, how string, now time.Time) error {
	where, args := `key = ?`, []any{key}
	if key == "" {
		where, args = `star = 0`, nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT OR REPLACE INTO feed_archive (key, source, title, detail, who, link, at, got, star, how, archived)
		SELECT key, source, title, detail, who, link, at, got, star, ?, ? FROM feed WHERE `+where, append([]any{how, now.Unix()}, args...)...); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM feed WHERE `+where, args...); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *store) feedState(k string) string {
	var v string
	s.db.QueryRow(`SELECT v FROM feed_state WHERE k = ?`, k).Scan(&v)
	return v
}

func (s *store) setFeedState(k, v string) {
	s.db.Exec(`INSERT INTO feed_state (k, v) VALUES (?, ?) ON CONFLICT(k) DO UPDATE SET v = excluded.v`, k, v)
}

// Feed is what is new and not dealt with yet, the newest first, of the sources that are on.
func (t *Compiler) Feed() []FeedItem {
	if t.store == nil {
		return nil
	}
	if t.feed == nil {
		t.topics = t.store.feedTopics()
		servers, _ := t.FeedServers()
		t.feed = t.FeedOptions().shown(t.store.feedItems(), servers)
		if t.feed == nil {
			t.feed = []FeedItem{}
		}
	}
	return t.feed
}

// FeedStatus is when the feed last looked, whether it looks now, what failed, and the
// sources it read.
func (t *Compiler) FeedStatus() (at time.Time, looking bool, failed string, sources []string) {
	if t.store == nil {
		return time.Time{}, false, "", nil
	}
	if s := t.store.feedState("at"); s != "" {
		at, _ = time.Parse(time.RFC3339, s)
	}
	if s := t.store.feedState("sources"); s != "" {
		sources = strings.Split(s, ",")
	}
	failed = t.store.feedState("error")
	if o := t.FeedOptions(); o.Chosen && len(o.Sources) == 0 { // no need to look to know that
		failed = FeedAllOff
		if servers, _ := t.FeedServers(); len(servers) > 0 && !slices.ContainsFunc(servers, FeedServer.Connected) {
			failed = FeedNoSources
		}
	}
	return at, t.feeding, failed, sources
}

// FeedSeen is when the user last reset the count of new things; those found after it are unseen.
func (t *Compiler) FeedSeen() time.Time {
	if t.store == nil {
		return time.Time{}
	}
	n, _ := strconv.ParseInt(t.store.feedState("seen"), 10, 64)
	return time.Unix(n, 0)
}

// SeeFeed resets the count of new things: all there is now has been seen.
func (t *Compiler) SeeFeed() {
	defer t.tell("SeeFeed")()
	if t.store == nil {
		return
	}
	t.store.setFeedState("seen", strconv.FormatInt(time.Now().Unix(), 10))
	t.feedVersion++
	t.Changed()
}

// StarFeed marks it important, or not: it stays on top, and Archive All leaves it.
func (t *Compiler) StarFeed(on bool, keys ...string) {
	defer t.tell("StarFeed", on, keys)()
	if t.store == nil {
		return
	}
	for _, key := range keys {
		t.store.db.Exec(`UPDATE feed SET star = ? WHERE key = ?`, on, key)
	}
	t.feed = nil
	t.feedVersion++
	t.Changed()
}

// DismissFeed archives them: kept in feed_archive, and no longer shown. An empty key: all but the starred.
func (t *Compiler) DismissFeed(keys ...string) {
	defer t.tell("DismissFeed", keys)()
	t.dropFeed("archived", keys...)
}

// AddFeedAll makes one task of several things: what they come to, with the link of the newest.
func (t *Compiler) AddFeedAll(title, detail string, items []FeedItem) {
	if len(items) == 0 {
		return
	}
	defer t.tell("AddFeedAll", title, detail, items)()
	text := title
	if detail != "" {
		text += " | " + detail
	}
	o := Origin{Who: items[0].Who, Via: items[0].Source}
	var keys []string
	for _, it := range items { // the newest first
		if it.Who != o.Who {
			o.Who = ""
		}
		if it.Source != o.Via {
			o.Via = ""
		}
		o.Link = cmpOr(o.Link, it.Link)
		keys = append(keys, it.Key)
	}
	t.AddFrom(text, o)
	t.dropFeed("task", keys...)
}

// AddFeed makes a task of it, with who it is from and through what.
func (t *Compiler) AddFeed(f FeedItem) {
	defer t.tell("AddFeed", f)()
	text := f.Title
	if f.Detail != "" {
		text += " | " + f.Detail
	}
	t.AddFrom(text, Origin{Who: f.Who, Via: f.Source, Link: f.Link})
	t.dropFeed("task", f.Key)
}

func (t *Compiler) dropFeed(how string, keys ...string) {
	if t.store == nil {
		return
	}
	for _, key := range keys {
		if err := t.store.archiveFeed(key, how, time.Now()); err != nil {
			t.Error = "Archive: " + err.Error()
		}
	}
	t.feed = nil
	t.feedVersion++
	t.Changed()
}

// FeedVersion is one more at each change of the feed.
func (t *Compiler) FeedVersion() int { return t.feedVersion }

// LookAtFeed looks now, unless it does already.
func (t *Compiler) LookAtFeed() {
	defer t.tell("LookAtFeed")()
	t.readFeed(true)
}

// noFeed: the test shell's demo and tests, which must not touch real sources.
func noFeed() bool {
	off := os.Getenv("TERMINUS_NO_FEED")
	return off != "" && off != "0"
}

// readFeed looks for new things when it is time (or now).
func (t *Compiler) readFeed(now bool) {
	if t.feeding || t.retired || t.store == nil || t.Account == nil || t.Post == nil { // (tests have none)
		return
	}
	if noFeed() {
		return
	}
	t.settleSources()
	o := t.FeedOptions()
	accounts := o.accounts()
	if len(accounts) == 0 { // none chosen: nothing to start a session for
		if now {
			t.LookAtServers()
		}
		return
	}
	last, _ := time.Parse(time.RFC3339, t.store.feedState("at"))
	tried, _ := time.Parse(time.RFC3339, t.store.feedState("tried"))
	if !now && t.Source == "" && last.IsZero() && tried.IsZero() {
		return // as with updates: once the user asked for it
	}
	counts, weeks := t.store.feedStats(time.Now())
	every := feedInterval(counts, weeks, time.Now())
	if !now && (time.Since(last) < every || time.Since(tried) < every) {
		return
	}
	since := map[string]time.Time{}
	for _, a := range accounts {
		since[a] = time.Now().Add(-feedFirst)
		if at := t.readAt(a, last); !at.IsZero() {
			since[a] = at.Add(-5 * time.Minute) // a little overlap: what came while it looked
		}
	}
	t.feeding = true
	t.feedVersion++
	t.Changed()
	start := time.Now()
	t.store.setFeedState("tried", start.Format(time.RFC3339))
	dir := t.dir()
	go func() {
		reads := readAccounts(accounts, func(account string) (r accountRead) {
			r.items, r.sources, r.err = readFeed(account, dir, since[account], o, &r.servers)
			return r
		})
		t.Post(func() {
			t.keepReads(reads, start)
			t.sortFeed(func() { // the new things show once they are sorted
				t.feeding = false
				t.feed = nil
				t.feedVersion++
				t.Changed()
			})
		})
	}()
}

// AddFrom adds a task on top, with who it is from and through what.
func (t *Compiler) AddFrom(text string, o Origin) {
	text = strings.Join(strings.Fields(text), " ")
	t.Add(text)
	if o.Label() == "" || t.store == nil {
		return
	}
	for _, it := range Parse(t.Text()) {
		if it.Text == text && it.ID != "" {
			t.store.setOrigin(it.ID, o)
			return
		}
	}
}

// --- reading the sources ---------------------------------------------------------------

// sourceServer: an MCP server that is a place where things come to the user.
var sourceServer = regexp.MustCompile(`(?i)mail|slack|atlassian|jira|confluence|calendar|outlook|teams|linear|github|gitlab|sentry|notion|discord|asana|trello|zendesk|intercom|meet`)

// readVerbs: a tool whose name starts with one of these only reads ("search_threads",
// "slack_read_channel", "getJiraIssue"); any other may send or change something.
var readVerbs = []string{"search", "read", "get", "list", "fetch", "find", "query", "lookup", "view", "show"}

// verb is the first word of a tool's name, past a name of its server: "slack_send_message" is
// "send", "listJiraIssueComments" is "list".
func verb(tool string) string {
	words := strings.FieldsFunc(regexp.MustCompile(`([a-z])([A-Z])`).ReplaceAllString(tool, "${1}_${2}"), func(r rune) bool { return r == '_' || r == '-' })
	for i, w := range words {
		w = strings.ToLower(w)
		if i == 0 && len(words) > 1 && sourceServer.MatchString(w) {
			continue
		}
		return w
	}
	return ""
}

// feedTools splits the tools of an account's sources into those the feed may use and those of
// the same servers that it must not.
func feedTools(tools []string, account string, o FeedOptions) (read, other []string, sources []string) {
	for _, name := range tools {
		rest, ok := strings.CutPrefix(name, "mcp__")
		if !ok {
			continue
		}
		server, tool, ok := strings.Cut(rest, "__")
		if !ok || !sourceServer.MatchString(server) {
			continue
		}
		if slices.Contains(readVerbs, verb(tool)) && o.wants(account, server, kindOf(server)) {
			read = append(read, name)
			s := strings.TrimPrefix(server, "claude_ai_")
			if !slices.Contains(sources, s) {
				sources = append(sources, s)
			}
		} else {
			other = append(other, name)
		}
	}
	return read, other, sources
}

// accountTools are the tools a Claude Code session of the account has: from the first line
// that it writes, before it asks the model anything; then it is stopped.
func accountTools(account, dir string) ([]string, []FeedServer, error) {
	words := []string{"exec", "claude", "-p", "--model", feedModel, "--output-format", "stream-json", "--verbose", "--no-session-persistence",
		"--max-turns", "1", "--tools", "''"}
	cmd := exec.Command(claude.Shell(), "-lc", strings.Join(words, " "))
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), claude.AccountEnv(account)...)
	cmd.Stdin = strings.NewReader("Answer only: ok")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	timer := time.AfterFunc(2*time.Minute, func() { cmd.Process.Kill() })
	defer timer.Stop()
	lines := bufio.NewScanner(out)
	lines.Buffer(make([]byte, 1<<20), 1<<24)
	for lines.Scan() {
		var m struct {
			Type, Subtype string
			Tools         []string     `json:"tools"`
			Servers       []FeedServer `json:"mcp_servers"`
		}
		if json.Unmarshal(lines.Bytes(), &m) == nil && m.Type == "system" && m.Subtype == "init" {
			return m.Tools, m.Servers, nil
		}
	}
	return nil, nil, fmt.Errorf("claude did not start")
}

// What FeedStatus says failed when there is nothing to read: no source connected, or all turned off.
const (
	FeedNoSources = "no source to read: connect mail, Slack or Jira to Claude (claude.ai connectors or MCP servers)"
	FeedAllOff    = "the options leave no source to read"
)

// readFeed asks a session with the sources' read-only tools what is new since then.
func readFeed(account, dir string, since time.Time, o FeedOptions, servers *[]FeedServer) ([]FeedItem, []string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, nil, err
	}
	tools, all, err := accountTools(account, dir)
	if err != nil {
		return nil, nil, err
	}
	*servers = all
	read, other, sources := feedTools(tools, account, o)
	if len(read) == 0 {
		if _, _, any := feedTools(tools, account, FeedOptions{account: account, SlackDMs: true, SlackMentions: true, JiraAssigned: true, JiraChanges: true}); len(any) > 0 {
			return nil, nil, errors.New(FeedAllOff)
		}
		return nil, nil, errors.New(FeedNoSources)
	}
	words := []string{"exec", "claude", "-p", "--model", feedModel, "--output-format", "json", "--no-session-persistence",
		"--max-turns", "40", "--tools", "''", "--disable-slash-commands",
		"--allowedTools=" + claude.ShellQuote(strings.Join(read, ",")),
		"--system-prompt", claude.ShellQuote(o.prompt(kindsOf(read)))}
	if len(other) > 0 {
		words = append(words, "--disallowedTools="+claude.ShellQuote(strings.Join(other, ",")))
	}
	cmd := exec.Command(claude.Shell(), "-lc", strings.Join(words, " "))
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), claude.AccountEnv(account)...)
	cmd.Stdin = strings.NewReader(fmt.Sprintf("Now: %s. Look at what came since %s (my time zone: %s). The sources you have: %s.",
		time.Now().Format(time.RFC3339), since.Format(time.RFC3339), time.Now().Format("MST"), strings.Join(sources, ", ")))
	cmd.WaitDelay = time.Second
	timer := time.AfterFunc(feedTimeout, func() { cmd.Process.Kill() })
	defer timer.Stop()
	out, err := cmd.Output()
	var r struct {
		Result  string `json:"result"`
		IsError bool   `json:"is_error"`
	}
	i := strings.Index(string(out), "{")
	if i < 0 || json.Unmarshal(out[i:], &r) != nil {
		if err == nil {
			err = fmt.Errorf("claude gave no answer")
		}
		return nil, nil, fmt.Errorf("%.300s", err.Error())
	}
	if r.IsError {
		return nil, nil, fmt.Errorf("%.300s", "Claude: "+r.Result)
	}
	items, err := parseFeed(r.Result)
	for i := range items {
		items[i].Account = account
	}
	return items, sources, err
}

// kindsOf are the kinds of the servers of these tools.
func kindsOf(tools []string) map[string]bool {
	kinds := map[string]bool{}
	for _, name := range tools {
		server, _, _ := strings.Cut(strings.TrimPrefix(name, "mcp__"), "__")
		kinds[kindOf(server)] = true
	}
	return kinds
}

// parseFeed takes the JSON array out of the answer.
func parseFeed(answer string) ([]FeedItem, error) {
	start, end := strings.Index(answer, "["), strings.LastIndex(answer, "]")
	if start < 0 || end < start {
		return nil, fmt.Errorf("%.200s", "the answer has no list: "+answer)
	}
	var raw []struct {
		Key, Source, Title, Detail, Who, Link, At string
	}
	if err := json.Unmarshal([]byte(answer[start:end+1]), &raw); err != nil {
		return nil, fmt.Errorf("the answer's list: %w", err)
	}
	var out []FeedItem
	for _, r := range raw {
		f := FeedItem{Key: strings.TrimSpace(r.Key), Source: strings.TrimSpace(r.Source), Title: strings.TrimSpace(r.Title),
			Detail: strings.TrimSpace(r.Detail), Who: strings.TrimSpace(r.Who), Link: strings.TrimSpace(r.Link)}
		if f.Title == "" {
			continue
		}
		f.Key = cmpOr(f.Key, f.Link, f.Source+"|"+f.Title)
		f.At, _ = time.Parse(time.RFC3339, strings.TrimSpace(r.At))
		if f.At.IsZero() {
			f.At = time.Now()
		}
		out = append(out, f)
	}
	return out, nil
}

func cmpOr(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

// FeedOptions are what the feed looks for: from which sources, of any Claude account, and in chat
// and Jira, what. Until the user chooses, the app's own list reads all that its account has.
type FeedOptions struct {
	Chosen        bool         `json:"chosen"`            // Sources says what to read, not Off
	Sources       []FeedSource `json:"sources,omitempty"` // what to read
	Worker        *string      `json:"worker,omitempty"`  // the account that does the list's work; nil: the one of its sessions
	Off           []string     `json:"off"`               // not chosen yet: the keys of the account's servers not to read
	SlackDMs      bool         `json:"slack_dms"`         // direct and group messages
	SlackMentions bool         `json:"slack_mentions"`    // mentions, and replies in the user's threads
	JiraAssigned  bool         `json:"jira_assigned"`     // issues given to the user
	JiraChanges   bool         `json:"jira_changes"`      // comments and changes on the user's issues
	Extra         string       `json:"extra"`             // the user's own words: what else, or what not

	account string // not chosen yet: whose servers it reads
}

func DefaultFeedOptions() FeedOptions {
	return FeedOptions{SlackDMs: true, SlackMentions: true, JiraAssigned: true, JiraChanges: true}
}

func (t *Compiler) SetFeedOptions(o FeedOptions) {
	defer t.tell("SetFeedOptions", o)()
	if t.store == nil {
		return
	}
	o.Extra = strings.TrimSpace(o.Extra)
	if t.store.feedState("error") == FeedAllOff { // that may be over now
		t.store.setFeedState("error", "")
	}
	if data, err := json.Marshal(o); err == nil {
		t.store.setFeedState("options", string(data))
	}
	t.feed = nil // what a source brought goes and comes back with it
	t.feedVersion++
	t.Changed()
}

// FeedServer is an MCP server of a Claude account that is a source: connected, or not (yet).
type FeedServer struct {
	Name    string `json:"name"`              // as Claude Code shows it: "claude.ai Slack"
	Key     string `json:"key"`               // as its tools' names have it: "claude_ai_Slack"
	Status  string `json:"status"`            // connected, needs-auth, failed, …
	Kind    string `json:"kind"`              // mail, chat, jira, calendar or other
	Account string `json:"account,omitempty"` // the Claude account that is logged in to it
}

// Label is its name without "claude.ai ".
func (s FeedServer) Label() string {
	name := strings.TrimPrefix(s.Name, "claude.ai ")
	if r, n := utf8.DecodeRuneInString(name); unicode.IsLower(r) { // a server of the user's: "sentry"
		name = string(unicode.ToUpper(r)) + name[n:]
	}
	return name
}

// KnownSources are sources the feed can read once they are connected (claude.ai connectors,
// or MCP servers of the same names).
var KnownSources = []FeedServer{
	{Name: "Gmail", Kind: "mail"}, {Name: "Outlook", Kind: "mail"}, {Name: "Slack", Kind: "chat"}, {Name: "Microsoft Teams", Kind: "chat"},
	{Name: "Atlassian", Kind: "jira"}, {Name: "Linear", Kind: "jira"}, {Name: "Asana", Kind: "jira"},
	{Name: "Google Calendar", Kind: "calendar"}, {Name: "GitHub", Kind: "other"}, {Name: "GitLab", Kind: "other"},
	{Name: "Sentry", Kind: "other"}, {Name: "Notion", Kind: "other"}, {Name: "Intercom", Kind: "other"}, {Name: "Zendesk", Kind: "other"},
}

var keyChars = regexp.MustCompile(`[^A-Za-z0-9_-]`)

// serverKey is a server's name as its tools' names have it.
func serverKey(name string) string { return keyChars.ReplaceAllString(name, "_") }

// sourceServers are the account's servers that are sources.
func sourceServers(servers []FeedServer) (out []FeedServer) {
	for _, s := range servers {
		if sourceServer.MatchString(s.Name) {
			s.Key, s.Kind = serverKey(s.Name), kindOf(s.Name)
			out = append(out, s)
		}
	}
	return out
}

// kindOf is what an MCP server is, as the options know it: mail, chat, jira, calendar, meetings or other.
func kindOf(server string) string {
	s := strings.ToLower(server)
	switch {
	case strings.Contains(s, "mail") || strings.Contains(s, "outlook"):
		return "mail"
	case strings.Contains(s, "slack") || strings.Contains(s, "teams") || strings.Contains(s, "discord"):
		return "chat"
	case strings.Contains(s, "atlassian") || strings.Contains(s, "jira") || strings.Contains(s, "linear") || strings.Contains(s, "asana") || strings.Contains(s, "trello"):
		return "jira"
	case strings.Contains(s, "calendar"):
		return "calendar"
	case strings.Contains(s, "meet"): // recorded meetings: transcripts and action items
		return "meetings"
	}
	return "other"
}

// wants is whether the options read an account's server.
func (o FeedOptions) wants(account, key, kind string) bool {
	if !o.On(account, key) {
		return false
	}
	switch kind {
	case "chat":
		return o.SlackDMs || o.SlackMentions
	case "jira":
		return o.JiraAssigned || o.JiraChanges
	}
	return true
}

// shown leaves out what came from sources that are off now; the starred stay. An item has only its
// source's name as Claude wrote it ("Slack"), so it goes when no server it can be from is on.
func (o FeedOptions) shown(items []FeedItem, servers []FeedServer) []FeedItem {
	if len(servers) == 0 {
		return items // not known yet
	}
	on := func(s FeedServer) bool { return o.wants(s.Account, s.Key, s.Kind) }
	any := slices.ContainsFunc(servers, on)
	return slices.DeleteFunc(items, func(it FeedItem) bool {
		if it.Star {
			return false
		}
		if !any {
			return true
		}
		kind, name := kindOf(it.Source), strings.ToLower(serverKey(it.Source))
		known := false
		for _, s := range servers {
			if s.Kind != kind || it.Account != unknownAccount && it.Account != s.Account || kind == "other" && (name == "" || !strings.Contains(strings.ToLower(s.Key), name)) {
				continue
			}
			if on(s) {
				return false
			}
			known = true
		}
		return known
	})
}

// prompt is what the session is told, for these options and the kinds of sources it reads.
func (o FeedOptions) prompt(kinds map[string]bool) string {
	var look []string
	if kinds["mail"] {
		look = append(look, "- Mail: new messages to the user in the inbox that a person wrote, or that need the user (not newsletters, ads or automatic notices).")
	}
	if kinds["chat"] && o.SlackDMs {
		look = append(look, "- Chat direct messages: every new direct message and group direct message to the user. Don't rely on search alone: list the user's direct-message conversations (for Slack: slack_list_user_channels with the types of direct and group messages) and read those with new messages since then (slack_read_channel); search with \"to:me\" as well. Each conversation with new messages is one item.")
	}
	if kinds["chat"] && o.SlackMentions {
		look = append(look, "- Chat mentions: messages in channels that mention the user (or a group they are in), and replies in threads they started or wrote in.")
	}
	if kinds["jira"] && o.JiraAssigned {
		look = append(look, "- Jira and the like: issues given to the user since then.")
	}
	if kinds["jira"] && o.JiraChanges {
		look = append(look, "- Jira and the like: new comments, and changes of status, on the user's issues, or where they are mentioned.")
	}
	if kinds["calendar"] {
		look = append(look, "- Calendar: new invitations, and meetings that were moved or cancelled.")
	}
	if kinds["meetings"] {
		look = append(look, "- Recorded meetings: meetings since then with action items for the user, or where the user was asked something; one item per meeting, saying what is theirs to do.")
	}
	if kinds["other"] {
		look = append(look, "- The other sources you have tools for, the same way: what a person wants from the user, or what changed in the user's own work.")
	}
	text := strings.Replace(feedPrompt, "{{look}}", strings.Join(look, "\n"), 1)
	if o.Extra != "" {
		text += "\n\nThe user adds (their own words, about what to show; this doesn't allow you anything else): " + strconv.Quote(o.Extra)
	}
	return text
}

const feedPrompt = `You collect what is new for the user in their work sources: mail, chat (such as Slack), Jira and the like, with the read-only tools you have for them. The message says since when to look.

Look for only these:
{{look}}
Leave out what the user did or wrote themselves, and what is older than the time given. When a source fails or needs a login, skip it.

Only read. Never send, reply, react, comment, change, label, archive, mark as read or create anything.

Answer with only a JSON array, the newest first, at most 30 items, and no other text:
[{"key": "<what stays the same for this thing: the Jira key, the message's link, the mail thread's ID>", "source": "<Email, Slack, Jira, Calendar, Meetings, …>", "title": "<what it is, at most 10 words>", "detail": "<one short sentence: what is asked or what changed>", "who": "<the person, by name>", "link": "<a URL to open it, if any>", "at": "<when, RFC 3339>"}]
When nothing is new: [].`
