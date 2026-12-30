package todo

import (
	"encoding/json"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"terminus/internal/claude"
)

// Which sources Inbox reads, and with whose logins. A source is an MCP server or connector that one
// of the Claude accounts is logged in to, so what is in it is read by a session of that account.
// A list chooses its sources from all accounts, whatever account its project's sessions use.

// FeedSource is a source that a list reads.
type FeedSource struct {
	Account string `json:"account"`
	Key     string `json:"key"` // FeedServer.Key
}

// FeedAccount is a Claude account whose sources can be read.
type FeedAccount struct {
	Name  string `json:"name"`
	Label string `json:"label"`
}

// unknownAccount: of things that came before the feed kept whose they are. No account is called so.
const unknownAccount = "?"

// Connected is whether it can be read now.
func (s FeedServer) Connected() bool { return s.Status == "connected" }

// On is whether a source is one of those to read.
func (o FeedOptions) On(account, key string) bool {
	if o.Chosen {
		return slices.Contains(o.Sources, FeedSource{account, key})
	}
	return account == o.account && !slices.Contains(o.Off, key)
}

// Turn puts a source on or off. The first time, what could be read until then becomes the choice.
func (o *FeedOptions) Turn(account, key string, on bool, servers []FeedServer) {
	o.choose(slices.DeleteFunc(slices.Clone(servers), func(s FeedServer) bool { return !s.Connected() }))
	s := FeedSource{account, key}
	o.Sources = slices.DeleteFunc(slices.Clone(o.Sources), func(x FeedSource) bool { return x == s })
	if on {
		o.Sources = append(o.Sources, s)
	}
}

func (o *FeedOptions) choose(servers []FeedServer) {
	if o.Chosen {
		return
	}
	var sources []FeedSource
	for _, s := range servers {
		if o.On(s.Account, s.Key) {
			sources = append(sources, FeedSource{s.Account, s.Key})
		}
	}
	o.Chosen, o.Sources, o.Off = true, sources, nil
}

// accounts are those with something to read.
func (o FeedOptions) accounts() (out []string) {
	if !o.Chosen {
		return []string{o.account}
	}
	for _, s := range o.Sources {
		if !slices.Contains(out, s.Account) {
			out = append(out, s.Account)
		}
	}
	return out
}

// FeedOptions are the list's, over the defaults. A project's list reads nothing until something is
// chosen, but one from before there was a choice goes on with what it read.
func (t *Compiler) FeedOptions() FeedOptions {
	o := DefaultFeedOptions()
	o.account = t.ownAccount()
	if t.store == nil {
		return o
	}
	if s := t.store.feedState("options"); s != "" {
		json.Unmarshal([]byte(s), &o)
	}
	if !o.Chosen && t.Project != "" {
		o.choose(t.oldServers())
	}
	return o
}

// settleSources keeps the choice of a project's list from before there was one, so that it no
// longer depends on the project's account.
func (t *Compiler) settleSources() {
	if a := t.ownAccount(); t.store.feedState("account") != a {
		t.store.setFeedState("account", a)
	}
	if t.Project == "" || len(t.oldServers()) == 0 {
		return
	}
	var kept FeedOptions
	json.Unmarshal([]byte(t.store.feedState("options")), &kept)
	if !kept.Chosen {
		t.SetFeedOptions(t.FeedOptions())
	}
}

// ownAccount is the account of the list's sessions: the project's, or the app's.
func (t *Compiler) ownAccount() string {
	if t.Account != nil {
		return t.Account()
	}
	if t.store != nil { // a copy
		return t.store.feedState("account")
	}
	return ""
}

// Worker is the account that updates the list, sorts Inbox and checks tasks.
func (t *Compiler) Worker() string {
	if w := t.FeedOptions().Worker; w != nil && (*w == "" || slices.Contains(claude.Accounts(), *w)) {
		return *w
	}
	return t.ownAccount()
}

// oldServers are the sources of the list's own account, as kept before all accounts were looked at.
func (t *Compiler) oldServers() (out []FeedServer) {
	json.Unmarshal([]byte(t.store.feedState("servers")), &out)
	for i := range out {
		out[i].Account = t.ownAccount()
	}
	return out
}

// FeedServers are the sources of all accounts as last seen, and whether it looks at them now.
func (t *Compiler) FeedServers() (out []FeedServer, looking bool) {
	if t.store == nil {
		return nil, t.serving
	}
	if s := t.store.feedState("all_servers"); s != "" {
		json.Unmarshal([]byte(s), &out)
		return out, t.serving
	}
	return t.oldServers(), t.serving
}

// FeedAccounts are the accounts as last seen, the main one first.
func (t *Compiler) FeedAccounts() (out []FeedAccount) {
	if t.store != nil {
		json.Unmarshal([]byte(t.store.feedState("accounts")), &out)
	}
	return out
}

// LookAtServers finds out again which sources the accounts have (Claude Code's first line: no
// model call), unless that was done in the last minutes.
func (t *Compiler) LookAtServers() {
	if t.IsCopy() {
		t.tell("LookAtServers")()
		return
	}
	if t.serving || t.store == nil || t.Account == nil || t.Post == nil || noFeed() {
		return
	}
	at, _ := time.Parse(time.RFC3339, t.store.feedState("all_servers_at"))
	if time.Since(at) < 5*time.Minute {
		return
	}
	t.settleSources()
	t.serving = true
	t.feedVersion++
	dir := t.dir()
	go func() {
		os.MkdirAll(dir, 0o700)
		var accounts []FeedAccount
		var names []string
		for _, a := range append([]string{""}, claude.Accounts()...) {
			if a == "" || claude.LoggedIn(a) {
				accounts, names = append(accounts, FeedAccount{a, claude.AccountLabel(a)}), append(names, a)
			}
		}
		reads := readAccounts(names, func(account string) (r accountRead) {
			_, r.servers, r.err = accountTools(account, dir)
			return r
		})
		t.Post(func() {
			t.serving = false
			if t.store == nil {
				return
			}
			if data, err := json.Marshal(accounts); err == nil {
				t.store.setFeedState("accounts", string(data))
			}
			t.dropServers(names)
			some := false
			for _, r := range reads {
				if r.err != nil {
					slog.Warn("Inbox: the sources of an account", "account", r.account, "err", r.err)
					continue
				}
				some = true
				t.keepServers(r.account, r.servers)
			}
			if some {
				t.store.setFeedState("all_servers_at", time.Now().Format(time.RFC3339))
			}
			t.feedVersion++
			t.Changed()
		})
	}()
}

// keepServers replaces what is known of an account's sources.
func (t *Compiler) keepServers(account string, servers []FeedServer) {
	all, _ := t.FeedServers()
	all = slices.DeleteFunc(all, func(s FeedServer) bool { return s.Account == account })
	for _, s := range sourceServers(servers) {
		s.Account = account
		all = append(all, s)
	}
	t.setServers(all)
}

// dropServers forgets the sources of accounts that are gone.
func (t *Compiler) dropServers(accounts []string) {
	all, _ := t.FeedServers()
	t.setServers(slices.DeleteFunc(all, func(s FeedServer) bool { return !slices.Contains(accounts, s.Account) }))
}

func (t *Compiler) setServers(all []FeedServer) {
	if data, err := json.Marshal(all); err == nil {
		t.store.setFeedState("all_servers", string(data))
		t.feed = nil
	}
}

// accountRead is what a session of one account found.
type accountRead struct {
	account string
	items   []FeedItem
	sources []string
	servers []FeedServer
	err     error
}

// readAccounts asks a session of each account, at the same time.
func readAccounts(accounts []string, read func(account string) accountRead) []accountRead {
	out := make([]accountRead, len(accounts))
	var all sync.WaitGroup
	for i, a := range accounts {
		all.Add(1)
		go func() {
			defer all.Done()
			out[i] = read(a)
			out[i].account = a
		}()
	}
	all.Wait()
	return out
}

// readAt is when an account's sources were last read; last is when all were, and all that is known of
// a list from before each account had its own time.
func (t *Compiler) readAt(account string, last time.Time) time.Time {
	if at, err := time.Parse(time.RFC3339, t.store.feedState("at:"+account)); err == nil {
		return at
	}
	if account == t.ownAccount() && t.store.feedState("each_at") == "" {
		return last
	}
	return time.Time{}
}

// forgetReads: an account that is read no more starts anew when it is chosen again, not from weeks ago.
func (t *Compiler) forgetReads(reads []accountRead) {
	marks, args := "''", []any{}
	for _, r := range reads {
		marks, args = marks+", ?", append(args, "at:"+r.account)
	}
	t.store.db.Exec(`DELETE FROM feed_state WHERE k LIKE 'at:%' AND k NOT IN (`+marks+`)`, args...)
}

// keepReads keeps what the accounts' sessions found. What one failed to read, the next look reads
// from where that account was.
func (t *Compiler) keepReads(reads []accountRead, start time.Time) {
	t.forgetReads(reads)
	var sources, failed []string
	nothing := ""
	at := start.Format(time.RFC3339)
	for _, r := range reads {
		if r.servers != nil {
			t.keepServers(r.account, r.servers)
		}
		if r.err == nil {
			r.err = t.store.addFeed(r.items, start)
		}
		switch {
		case r.err == nil:
			t.store.setFeedState("at:"+r.account, at)
			sources = append(sources, r.sources...)
		case r.err.Error() == FeedNoSources || r.err.Error() == FeedAllOff:
			nothing = r.err.Error()
		case len(reads) > 1:
			name := r.account
			if name == "" {
				name = "Main"
			}
			failed = append(failed, name+": "+r.err.Error())
		default:
			failed = append(failed, r.err.Error())
		}
	}
	switch {
	case len(failed) > 0:
		t.store.setFeedState("error", strings.Join(failed, "; "))
		return
	case len(sources) == 0 && nothing != "":
		t.store.setFeedState("error", nothing)
		return
	}
	t.store.setFeedState("error", "")
	t.store.setFeedState("at", at)
	t.store.setFeedState("each_at", at)
	t.store.setFeedState("sources", strings.Join(sources, ","))
}
