package server

import (
	"cmp"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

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
	Request  string    `json:"request,omitempty"`  // that can be allowed from the notice
	Vault    string    `json:"vault,omitempty"`    // that can be renewed
	Computer string    `json:"computer,omitempty"` // the name of another one, which said it to this one
	At       time.Time `json:"at"`
	Focus    string    `json:"focus,omitempty"` // the device that is to show it (Call.From); "": the computer it is on
	Shown    bool      `json:"shown,omitempty"` // on this computer's desktop, or it was before
}

// Notices are all there are now.
type Notices struct {
	All []Notice `json:"all"`
}

// eventFresh is how long a task's news waits for a client. What a session has to say goes by itself.
const eventFresh = 24 * time.Hour

type notices struct {
	mu      sync.Mutex
	all     []Notice
	seen    map[string]Notice // those the user has looked at, while they still hold
	looking map[*conn]string  // the session (its ID) that shows in a client whose user is there
	far     map[any][]Notice  // other computers'
	news    map[chan struct{}]bool
}

func newNotices() *notices {
	return &notices{seen: map[string]Notice{}, looking: map[*conn]string{}, far: map[any][]Notice{}, news: map[chan struct{}]bool{}}
}

// changed is called with mu held.
func (n *notices) changed() {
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
	if i >= 0 {
		n.all = slices.Delete(n.all, i, i+1)
		defer n.changed()
	}
	if now.Session != "" && n.looked(now.Session) {
		n.seen[id] = *now
		return
	}
	n.all = append(n.all, *now)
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
	for _, o := range now.All {
		if o.Computer != "" { // no further: that one can say it itself
			continue
		}
		o.ID, o.Computer = name+"/"+o.ID, name
		i := slices.IndexFunc(was, func(b Notice) bool { return b.ID == o.ID && b.same(o) })
		o.Shown = i >= 0 && was[i].Shown
		n.far[who] = append(n.far[who], o)
	}
}

func (n *notices) list() Notices {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.all = slices.DeleteFunc(n.all, func(o Notice) bool { return o.Kind == "event" && time.Since(o.At) > eventFresh })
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
	return &Notice{Kind: "event", Title: title, Body: body, Urgent: true}
}

const vaultEndsSoon = 30 * time.Minute

// watchNotices sees to what isn't said when it happens: AWS Vault, and what computers don't share.
func (s *Server) watchNotices(done <-chan struct{}) {
	news, stop := s.listen()
	defer stop()
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		s.lookForNotices()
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
		if asked && !here && (used[v.ID] || v.For != "") {
			asks = &Notice{Kind: "vault", Title: "AWS Vault needs you", Urgent: true,
				Body: "A session needs access to AWS. It asks for your YubiKey or passphrase when you come to the window."}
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
