package server

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"terminus/internal/claude"
	"terminus/internal/markdown"
	"terminus/internal/todo"
	"terminus/internal/vault"
)

// What the user should know of while they look elsewhere. The server says what that is now, and
// each client shows what is new to it in its own way, and takes away what is no longer there. While
// no app runs on this computer, the server shows it on the desktop itself (desktop.go).

// Notice is one thing to know of.
type Notice struct {
	ID       string    `json:"id"`
	Kind     string    `json:"kind"` // waiting, finished, failed: a session; event: a task can go on; vault, vault-ends, differ; join: a computer wants to; foreign: Claude may check a task that another computer wrote
	Title    string    `json:"title"`
	Body     string    `json:"body,omitempty"`
	Urgent   bool      `json:"urgent,omitempty"`
	Session  string    `json:"session,omitempty"` // its ID, and Key names it for a call
	Key      string    `json:"key,omitempty"`
	Request  string    `json:"request,omitempty"` // that can be allowed from the notice
	Vault    string    `json:"vault,omitempty"`   // that can be renewed
	List     string    `json:"list,omitempty"`    // the to-do list (its ID) and the task it is about
	Task     string    `json:"task,omitempty"`
	Computer string    `json:"computer,omitempty"` // the name of another one, which said it to this one
	At       time.Time `json:"at"`
	Focus    string    `json:"focus,omitempty"` // the device that is to show it (Call.From); "": the computer it is on
	Over     bool      `json:"over,omitempty"`  // in the history: it no longer holds, such as a question that was answered
	Shown    bool      `json:"shown,omitempty"` // on this computer's desktop, or it was before
}

// Notices are all there are now.
type Notices struct {
	All []Notice `json:"all"`
}

// eventFresh is how long a task's news waits for the user, who may be away for days. It goes before
// that once they have seen it or the task is done. What a session has to say goes by itself.
const eventFresh = 7 * 24 * time.Hour

// How much of the history is kept.
const (
	pastKept = 30 * 24 * time.Hour
	pastMost = 200
)

type notices struct {
	mu      sync.Mutex
	all     []Notice
	seen    map[string]Notice // those the user has looked at, while they still hold
	looking map[*conn]string  // the session (its ID) that shows in a client whose user is there
	far     map[any][]Notice  // other computers'
	news    map[chan struct{}]bool
	past    []Notice // all that the user was told, the newest last
	file    string   // keeps what is to outlive the server (noticesKept); "": none
	saved   []byte   // what it has
}

func newNotices() *notices {
	return &notices{seen: map[string]Notice{}, looking: map[*conn]string{}, far: map[any][]Notice{}, news: map[chan struct{}]bool{}}
}

// noticesKept is what outlives the server.
type noticesKept struct {
	Events []Notice `json:"events"` // the tasks' news, which nobody says again
	Past   []Notice `json:"past"`
}

func (n *notices) keepIn(file string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.file = file
	var kept noticesKept
	claude.ReadJSON(file, &kept)
	n.past = append(kept.Past, n.past...)
	for _, o := range kept.Events {
		if o.Kind == "event" && o.ID != "" && n.index(o.ID) < 0 {
			n.all = append(n.all, o)
		}
	}
	n.changed()
}

func (n *notices) save() {
	kept := noticesKept{Events: slices.DeleteFunc(slices.Clone(n.all), func(o Notice) bool { return o.Kind != "event" }), Past: n.past}
	data, err := json.Marshal(kept)
	if err == nil && !bytes.Equal(data, n.saved) {
		n.saved = data
		err = claude.WriteFile(n.file, data, 0o600)
	}
	if err != nil {
		slog.Warn("the notices were not saved", "error", err)
	}
}

// remember puts what the user is told into the history. Instead: it is the same matter put in other
// words, before they have seen it.
func (n *notices) remember(o Notice, instead *Notice) {
	if instead != nil {
		n.past = slices.DeleteFunc(n.past, func(p Notice) bool { return p.ID == instead.ID && p.At.Equal(instead.At) })
	}
	n.past = append(n.past, o)
	n.past = slices.DeleteFunc(n.past, func(p Notice) bool { return time.Since(p.At) > pastKept })
	n.past = slices.Clone(n.past[max(0, len(n.past)-pastMost):])
}

// history is all that the user was told, the newest first.
func (n *notices) history() []Notice {
	n.mu.Lock()
	defer n.mu.Unlock()
	holds := map[string]time.Time{}
	for _, o := range n.seen {
		holds[o.ID] = o.At
	}
	for _, all := range n.far {
		for _, o := range all {
			holds[o.ID] = o.At
		}
	}
	for _, o := range n.all {
		holds[o.ID] = o.At
	}
	out := slices.Clone(n.past)
	for i := range out {
		at, ok := holds[out[i].ID]
		out[i].Over = !ok || !at.Equal(out[i].At)
	}
	slices.SortStableFunc(out, func(a, b Notice) int { return b.At.Compare(a.At) })
	return out
}

// changed is called with mu held.
func (n *notices) changed() {
	if n.file != "" {
		n.save()
	}
	for w := range n.news {
		select {
		case w <- struct{}{}:
		default:
		}
	}
}

func (n *notices) index(id string) int {
	return slices.IndexFunc(n.all, func(o Notice) bool { return o.ID == id })
}

func (n Notice) same(o Notice) bool {
	n.At, o.At, n.Shown, o.Shown = time.Time{}, time.Time{}, false, false
	return n == o
}

// set says what there is to know under this ID; nil: nothing.
func (n *notices) set(id string, now *Notice) {
	n.mu.Lock()
	defer n.mu.Unlock()
	i := n.index(id)
	if now == nil {
		delete(n.seen, id)
		if i >= 0 {
			n.all = slices.Delete(n.all, i, i+1)
			n.changed()
		}
		return
	}
	now.ID, now.At = id, time.Now()
	if i >= 0 && n.all[i].same(*now) {
		return
	}
	if was, ok := n.seen[id]; ok && was.same(*now) {
		return
	}
	delete(n.seen, id)
	var instead *Notice
	if i >= 0 {
		if was := n.all[i]; was.Kind == now.Kind && was.Body == now.Body && was.Request == now.Request {
			instead = &was
		}
		n.all = slices.Delete(n.all, i, i+1)
		defer n.changed()
	}
	if now.Session != "" && n.looked(now.Session) {
		n.seen[id] = *now
		return
	}
	n.all = append(n.all, *now)
	n.remember(*now, instead)
	n.changed()
}

func (n *notices) looked(session string) bool {
	for _, id := range n.looking {
		if id == session {
			return true
		}
	}
	return false
}

// look says which session a client's user looks at now; "": none.
func (n *notices) look(k *conn, session string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if session == "" {
		delete(n.looking, k)
		return
	}
	n.looking[k] = session
	left := len(n.all)
	n.all = slices.DeleteFunc(n.all, func(o Notice) bool {
		if o.Session == session {
			n.seen[o.ID] = o
		}
		return o.Session == session
	})
	if len(n.all) != left {
		n.changed()
	}
}

// renamed: a session goes on with another ID, after /clear.
func (n *notices) renamed(old, id string) {
	n.set("session/"+old, nil)
	n.mu.Lock()
	defer n.mu.Unlock()
	for k, is := range n.looking {
		if is == old {
			n.looking[k] = id
		}
	}
}

// shown: the user has been told of these on this computer.
func (n *notices) shown(ids ...string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	mark := func(all []Notice) {
		for i := range all {
			if slices.Contains(ids, all[i].ID) && !all[i].Shown {
				all[i].Shown = true
				n.changed()
			}
		}
	}
	mark(n.all)
	for _, all := range n.far {
		mark(all)
	}
}

// dismissed: the user has seen this one, on any device; "": all of them. It comes back only with
// something new to say. A computer that wants to join waits for an answer, and stays.
func (n *notices) dismissed(id string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	away := func(o Notice) bool {
		if id != "" && o.ID != id || o.Kind == "join" {
			return false
		}
		n.seen[o.ID] = o
		return true
	}
	left := len(n.all)
	n.all = slices.DeleteFunc(n.all, away)
	gone := len(n.all) != left
	for who, all := range n.far {
		n.far[who] = slices.DeleteFunc(slices.Clone(all), away)
		gone = gone || len(n.far[who]) != len(all)
	}
	if gone {
		n.changed()
	}
}

// settle takes away the news of a list's tasks that are done or gone.
func (n *notices) settle(list string, open func(task string) bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	left := len(n.all)
	n.all = slices.DeleteFunc(n.all, func(o Notice) bool { return o.Kind == "event" && o.List == list && !open(o.Task) })
	if len(n.all) != left {
		n.changed()
	}
}

// expire takes away what is too old.
func (n *notices) expire() {
	n.mu.Lock()
	defer n.mu.Unlock()
	left := len(n.all)
	n.all = slices.DeleteFunc(n.all, func(o Notice) bool { return o.Kind == "event" && time.Since(o.At) > eventFresh })
	if len(n.all) != left {
		n.changed()
	}
}

// from takes in what another computer says; nil: its connection is gone.
func (n *notices) from(who any, name string, now *Notices) {
	n.mu.Lock()
	defer n.mu.Unlock()
	defer n.changed()
	was := n.far[who]
	delete(n.far, who)
	if now == nil {
		return
	}
	for id := range n.seen { // the same once more is news
		if there, ok := strings.CutPrefix(id, name+"/"); ok && !slices.ContainsFunc(now.All, func(o Notice) bool { return o.ID == there }) {
			delete(n.seen, id)
		}
	}
	for _, o := range now.All {
		if o.Computer != "" { // no further: that one can say it itself
			continue
		}
		o.ID, o.Computer = name+"/"+o.ID, name
		if seen, ok := n.seen[o.ID]; ok && seen.same(o) && seen.At.Equal(o.At) {
			continue
		}
		i := slices.IndexFunc(was, func(b Notice) bool { return b.ID == o.ID && b.same(o) })
		o.Shown = i >= 0 && was[i].Shown
		n.far[who] = append(n.far[who], o)
		if !slices.ContainsFunc(n.past, func(p Notice) bool { return p.ID == o.ID && p.At.Equal(o.At) }) {
			n.remember(o, nil)
		}
	}
}

func (n *notices) list() Notices {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := Notices{All: append([]Notice{}, n.all...)}
	for _, all := range n.far {
		out.All = append(out.All, all...)
	}
	slices.SortStableFunc(out.All, func(a, b Notice) int { return cmp.Or(a.At.Compare(b.At), strings.Compare(a.ID, b.ID)) })
	return out
}

// follow calls f with them, now and when they change, until done is closed or f fails.
func (n *notices) follow(done <-chan struct{}, f func(Notices) error) {
	news := make(chan struct{}, 1)
	n.mu.Lock()
	n.news[news] = true
	n.mu.Unlock()
	defer func() {
		n.mu.Lock()
		delete(n.news, news)
		n.mu.Unlock()
	}()
	for f(n.list()) == nil {
		select {
		case <-news:
		case <-done:
			return
		}
	}
}

// --- what there is to know --------------------------------------------------------------------

// ThisDevice names the desktop of this computer among the user's devices.
func ThisDevice() string {
	name, _ := os.Hostname()
	return "desktop@" + name
}

// name is that of the device a call without one comes from.
func (k *conn) name() string {
	if k.device {
		return "another"
	}
	return ThisDevice()
}

// usedBy moves the session's focus to the device where the user does something in it: its notices
// come there. One that nobody used, as of a task, has none.
func (h *Session) usedBy(c *Call, device string) {
	switch c.Do {
	case "start", "reload", "color", "icon": // the app's own doing
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.focus != device {
		h.focus = device
		h.Changed()
	}
}

// tell says what the user should know of the session now. mu is held.
func (h *Session) tell() {
	if h.notices == nil || h.closed { // (what it said last still counts)
		return
	}
	now := h.last // how its last turn ended
	switch p := h.s.Pending; {
	case h.check && len(h.watchers) == 0: // the to-do list says what a check found
		now = nil
	case len(p) > 0:
		now = &Notice{Kind: "waiting", Urgent: true, Body: h.s.WaitingText()}
		if !p[0].IsQuestion() {
			now.Body += "\n" + p[0].Detail()
			if p[0].CanAllow() {
				now.Request = p[0].ID
			}
		}
	case h.s.Busy:
		now, h.last = nil, nil
	}
	if now != nil {
		o := *now
		o.Session, o.Key, o.Title = h.s.ID, h.key, cmp.Or(h.s.Title, baseName(h.s.Cwd))
		o.Focus = h.focus
		now = &o
	}
	if now != nil || h.noticed || h.s.Busy { // not when it is only opened again: it can still be news
		h.notices.set("session/"+h.s.ID, now)
	}
	h.noticed = now != nil
}

func baseName(path string) string { return path[strings.LastIndex(path, "/")+1:] }

// endNotice says how the turn that is over ended; nil: nothing the user should know.
func (h *Session) endNotice(failed bool) *Notice {
	if failed {
		return &Notice{Kind: "failed", Urgent: true, Body: "Stopped: " + h.s.Error}
	}
	if h.s.Interrupted {
		return nil
	}
	for i := len(h.rows) - 1; i >= 0 && h.rows[i].Prompt == nil; i-- {
		if t := h.rows[i].Text; t != nil && markdown.IsFullAnswer(t.Text) {
			return &Notice{Kind: "finished", Body: markdown.PlainStart(t.Text, 200)}
		}
	}
	return nil // a short answer is no news
}

// eventNotice: what a task waited for happened.
func eventNotice(list string, e todo.Event) *Notice {
	title := "A task can go on"
	for _, theme := range todo.Parse(list) {
		var find func([]*todo.Item)
		find = func(items []*todo.Item) {
			for _, it := range items {
				if it.ID == e.Item {
					title, _ = todo.Split(it.Text)
				}
				find(it.Children)
			}
		}
		find([]*todo.Item{theme})
	}
	body := "It's time: " + e.Label()
	if !e.ToCheck() && e.At.IsZero() {
		body = "Its turn: " + e.Label()
	}
	if e.ToCheck() {
		body = "Happened: " + e.Label()
		if e.Note != "" {
			body += "\n" + e.Note
		}
	}
	return &Notice{Kind: "event", Title: title, Body: body, Urgent: true, Task: e.Item}
}

// Whether the user was told that AWS Vault needs them, since it was last unlocked (Server.vaultTold).
const (
	tellsNow = iota + 1
	toldBefore
)

const vaultEndsSoon = 30 * time.Minute

// watchNotices sees to what isn't said when it happens: AWS Vault, and what computers don't share.
func (s *Server) watchNotices(done <-chan struct{}) {
	news, stop := s.listen()
	defer stop()
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		s.dropVaults()
		s.lookForNotices()
		s.notices.expire()
		select {
		case <-news:
		case <-tick.C:
		case <-done:
			return
		}
		select {
		case <-time.After(overviewPause):
		case <-done:
			return
		}
	}
}

func (s *Server) lookForNotices() {
	used := map[string]bool{}
	for _, st := range s.states() {
		used[st.Vault] = true
	}
	s.presentMu.Lock()
	here := len(s.here) > 0
	s.presentMu.Unlock()
	var asks, ends *Notice
	for _, v := range s.vaultStates() {
		asked := v.State == vault.Asking || v.State == vault.Locked && v.Wanted
		switch told := s.vaultTold[v.ID]; {
		case v.Ready:
			delete(s.vaultTold, v.ID)
		case asked && !here && (used[v.ID] || v.For != "") && told != toldBefore:
			s.vaultTold[v.ID] = tellsNow
			asks = &Notice{Kind: "vault", Title: "AWS Vault needs you", Urgent: true,
				Body: "A session needs access to AWS. It asks for your YubiKey or passphrase when you come to the window."}
		case told == tellsNow || here && (asked || v.State == vault.Touch): // once is enough
			s.vaultTold[v.ID] = toldBefore
		}
		if left := time.Until(v.Until); v.Ready && used[v.ID] && left > 0 && left < vaultEndsSoon {
			at := v.Until.Local().Format("15:04") // not the minutes left: it would be news each minute
			ends = &Notice{Kind: "vault-ends", Title: "AWS access ends at " + at, Vault: v.ID,
				Body: "Renew it now, or you are asked when a session needs it. Sessions go on."}
		}
	}
	s.notices.set("vault", asks)
	s.notices.set("vault-ends", ends)
	var differ *Notice
	if n := s.sharer.differ(); n > 0 {
		what := "One changed skill, hook or setting waits"
		if n > 1 {
			what = fmt.Sprintf("%d changed skills, hooks or settings wait", n)
		}
		differ = &Notice{Kind: "differ", Title: "Changes from another computer", Body: what + " for you. Look at them in Preferences > Server."}
	}
	s.notices.set("differ", differ)
}
