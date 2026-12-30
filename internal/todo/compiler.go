package todo

import (
	"crypto/sha1"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"terminus/internal/claude"
)

//go:embed prompt.md
var prompt string

// LookOnly goes after every check that is approved: the to-do list may change nothing but its
// own file.
const LookOnly = "Only look and report: don't change, create, comment on, merge or deploy anything, and don't edit any files. Answer here in the chat."

const (
	timeout      = 15 * time.Minute
	answerDelay  = 20 * time.Second // after you answer or add something (more may follow)
	notesSettle  = time.Minute      // the user's list is left alone this long (they may still be typing)
	notesEvery   = 5 * time.Minute  // at most this often for changes in that list and Jira
	workEvery    = 30 * time.Minute // and for what happened in sessions and notes
	jiraEvery    = 5 * time.Minute
	retry        = 10 * time.Minute // after an error
	firstDays    = 7                // how far back the first compile looks
	closedDays   = 7                // how long finished things are shown
	rememberDays = 120              // what was ticked, answered and dismissed
	historyKeep  = 100
	maxQuestions = 6
)

// Entry is something ticked, added or closed.
type Entry struct {
	Text  string  `json:"text"`
	Theme string  `json:"theme,omitempty"`
	At    float64 `json:"at"`
	Under string  `json:"under,omitempty"` // a subtask: the title of its task
	How   string  `json:"how,omitempty"`   // it was closed but not done: "not tried", "dropped"
}

func stamp(t time.Time) float64 { return float64(t.UnixMilli()) / 1000 }

func (e Entry) Time() time.Time { return time.UnixMilli(int64(e.At * 1000)) }
func (e Entry) line() string {
	theme := ""
	if e.Theme != "" {
		theme = e.Theme + ": "
	}
	if e.Under != "" {
		return theme + e.Text + " (a subtask of \"" + e.Under + "\")"
	}
	if e.How != "" {
		return theme + e.Text + " (" + e.How + ": closed, not done)"
	}
	return theme + e.Text
}

// Question is what Claude needs from the user: an answer, or leave to run a check.
type Question struct {
	ID      string   `json:"id,omitempty"`
	Kind    string   `json:"kind"` // question or run
	About   string   `json:"about"`
	Text    string   `json:"text"`
	Options []string `json:"options,omitempty"`
	Label   string   `json:"label,omitempty"`
	Prompt  string   `json:"prompt,omitempty"`
	Allow   []string `json:"allow,omitempty"` // tools a run may use without asking
}

type answer struct {
	ID     string  `json:"id"`
	Kind   string  `json:"kind"`
	About  string  `json:"about"`
	Text   string  `json:"text"`
	How    string  `json:"how"`
	Answer string  `json:"answer"`
	At     float64 `json:"at"`
	Used   bool    `json:"used"` // Claude has seen it
}

// State is what is kept besides the list (the same as Claude Terminal's).
type State struct {
	Ticked     []Entry                 `json:"ticked"`
	Added      []Entry                 `json:"added"`
	Closed     *[]Entry                `json:"closed,omitempty"` // nil before the first compile
	Answers    []answer                `json:"answers"`
	Questions  []Question              `json:"questions"`
	Checks     []Check                 `json:"checks,omitempty"`
	Changes    []string                `json:"changes"`
	Collapsed  []string                `json:"collapsed"`
	HideDone   bool                    `json:"hide_done"`
	ShowNav    bool                    `json:"show_nav,omitempty"` // the themes' list at the left of the list
	Offsets    map[string]int64        `json:"offsets"`
	Jira       map[string][3]string    `json:"jira"` // status, summary, updated
	MRs        map[string]MergeRequest `json:"mrs"`
	Compiled   float64                 `json:"compiled_at,omitempty"`
	StaleAsked float64                 `json:"stale_asked,omitempty"` // when the user last said what of the untouched tasks to keep
	Notes      *string                 `json:"notes,omitempty"`       // the user's list then
	NotesFile  string                  `json:"notes_file,omitempty"`  // which file that was
	Sort       string                  `json:"sort,omitempty"`        // how the tab sorts it: oldest, smallest, biggest; else newest first
	Seen       map[string]float64      `json:"seen,omitempty"`        // when each item was first seen, by its text
	SeenText   map[string]string       `json:"seen_text,omitempty"`   // the text of the items in Seen known by ID
	SeenDated  bool                    `json:"seen_dated,omitempty"`  // the history dated them
	Resolving  map[string]float64      `json:"resolving,omitempty"`   // when a session last checked whether a task is done, by its key
	NotDone    map[string]Entry        `json:"not_done,omitempty"`    // why a task checked is not done yet, by its key
}

// Compiler decides when to compile the list, and does it. All of it is for one goroutine (the
// app's), to which Post brings what is done in others.
type Compiler struct {
	*Config
	State  State
	Issues []Issue
	Error  string

	Post    func(func())
	After   func(time.Duration, func())
	Changed func() // show it
	Scope   func() Scope
	Account func() string
	Other   func() bool   // whether the other app keeps the list now
	OnEvent func(e Event) // a task's event happened (a check found it)
	ask     func(message string) (string, error)

	busy, forced, paused, looking, linking, reading, titling bool
	titlesAt                                                 time.Time // when long tasks were last given titles
	store                                                    *store    // where the list is kept
	text                                                     string    // the list, as kept
	version                                                  int       // one more at each change of it
	bad                                                      int       // answers in a row that could not be used
	jiraAt, linksAt, retryAt, triedAt, pokedAt, expiredAt    time.Time
	talks                                                    map[string]taskTalk // tasks' sessions, by ID
	quick                                                    func(system, message string) (string, error)
	feed                                                     []FeedItem           // the feed as kept; nil: read it again
	topics                                                   map[string]FeedTopic // the feed's, read with it
	feeding, serving                                         bool                 // the feed reads its sources; finds out which there are
	feedVersion                                              int

	// What a list's server does for its checks.
	Run   func(q Question)     // has a session look into it
	Allow func(session string) // gives that session what it asks for
	End   func(session string) // stops it

	dating, retired bool

	// Of a copy (copy.go):
	send                 func(Action)
	telling              int // a method that was sent calls others
	changedHere, canUndo bool
}

func NewCompiler(c *Config) *Compiler {
	t := &Compiler{Config: c}
	t.ask = t.askClaude
	t.quick = func(system, message string) (string, error) {
		return t.runClaude("haiku", system, message, 2*time.Minute)
	}
	t.moveOld()
	claude.ReadJSON(t.stateFile(), &t.State)
	t.open()
	if t.store != nil && !t.store.loadTasks(&t.State) {
		t.store.saveTasks(&t.State) // the first time: from state.json, which keeps it until its next save
	}
	t.takeOver()
	t.endChecks()
	if t.State.Offsets == nil {
		t.State.Offsets = map[string]int64{}
	}
	claude.ReadJSON(t.jiraFile(), &t.Issues)
	return t
}

func dir() string { return filepath.Join(claude.StateHome(), "terminus", "todo") }

// dir has what is known about this list: each file has its own.
func (t *Compiler) dir() string {
	return filepath.Join(dir(), fmt.Sprintf("%x", sha1.Sum([]byte(t.Target)))[:12])
}

// moveOld takes what was kept when there was only the app's list.
func (t *Compiler) moveOld() {
	if _, err := os.Stat(filepath.Join(dir(), "state.json")); err != nil || t.Project != "" || os.MkdirAll(t.dir(), 0o700) != nil {
		return
	}
	for _, name := range []string{"state.json", "jira.json", "history"} {
		os.Rename(filepath.Join(dir(), name), filepath.Join(t.dir(), name))
	}
}

func (t *Compiler) stateFile() string { return filepath.Join(t.dir(), "state.json") }
func (t *Compiler) jiraFile() string  { return filepath.Join(t.dir(), "jira.json") }
func (t *Compiler) history() []string {
	files, _ := filepath.Glob(filepath.Join(t.dir(), "history", "*.md"))
	return files // by time
}

// open reads the list from its database. The first time, it takes the list from the Markdown
// file it was kept in before, which then stays only as a copy (".imported").
func (t *Compiler) open() {
	s, err := openStore(filepath.Join(t.dir(), "todo.db"))
	if err != nil {
		t.Error = "the list could not be opened: " + err.Error()
		return
	}
	t.store, s.who = s, "you"
	if t.text, err = s.load(); err != nil {
		t.Error = "the list could not be read: " + err.Error()
		return
	}
	if t.text == "" && t.Target != "" {
		if old := read(t.Target); strings.TrimSpace(old) != "" {
			if err := t.keep(old); err != nil {
				t.Error = err.Error()
			} else {
				os.Rename(t.Target, t.Target+".imported")
			}
		}
	}
}

// takeOver goes on from the other app's state, if that is newer, and from the list it kept.
func (t *Compiler) takeOver() {
	var other State
	if t.Import != "" && claude.ReadJSON(t.Import, &other) && other.Compiled > t.State.Compiled {
		if file := read(t.PausedTarget); strings.TrimSpace(file) != "" && t.store != nil {
			t.keep(file)
		}
		other.Checks = t.State.Checks
		other.Sort = t.State.Sort
		other.ShowNav = t.State.ShowNav
		other.Collapsed, other.HideDone = t.State.Collapsed, t.State.HideDone || t.State.Compiled == 0 && other.HideDone
		t.State = other
	}
}

func (t *Compiler) save() {
	if t.IsCopy() || t.retired {
		return
	}
	s, old := &t.State, stamp(time.Now().AddDate(0, 0, -rememberDays))
	if s.Closed != nil {
		recent := stamp(time.Now().AddDate(0, 0, -closedDays-7))
		*s.Closed = slices.DeleteFunc(*s.Closed, func(e Entry) bool { return e.At < recent })
	}
	for _, list := range []*[]Entry{&s.Ticked, &s.Added} {
		*list = slices.DeleteFunc(*list, func(e Entry) bool { return e.At < old })
	}
	s.Answers = slices.DeleteFunc(s.Answers, func(a answer) bool { return a.At < old })
	kept := *s // what state.json has: the tasks' own data is in the database
	if t.store != nil {
		if err := t.store.saveTasks(s); err != nil {
			t.Error = "its state could not be saved: " + err.Error()
			return
		}
		kept.Seen, kept.SeenText, kept.Resolving, kept.NotDone = nil, nil, nil, nil
	}
	data, err := json.Marshal(kept)
	if err == nil {
		err = claude.WriteFile(t.stateFile(), data, 0o600)
	}
	if err != nil {
		t.Error = "its state could not be saved: " + err.Error()
	}
}

func (t *Compiler) SaveView() {
	defer t.tell("SetView", View{t.State.Collapsed, t.State.HideDone, t.State.ShowNav, t.State.Sort})()
	t.save()
	t.Changed()
}

// Text is the list as it is now, also when another process changed it.
func (t *Compiler) Text() string {
	if t.store != nil && t.store.changed() {
		if text, err := t.store.load(); err == nil {
			t.text = text
			t.version++
		}
	}
	return t.text
}

// Version changes whenever the list does.
func (t *Compiler) Version() int { t.Text(); return t.version }
func (t *Compiler) Busy() bool   { return t.busy || t.forced }
func (t *Compiler) Paused() bool { return t.paused }

// ShownThere says whether the other app has a To Do tab. Without one it leaves the list alone.
func (c *Config) ShownThere() bool {
	var state struct {
		Windows []struct {
			Todo bool `json:"todo"`
		} `json:"windows"`
	}
	if c.PausedState == "" || !claude.ReadJSON(c.PausedState, &state) {
		return true
	}
	for _, w := range state.Windows {
		if w.Todo {
			return true
		}
	}
	return false
}

// check sees whether the other app keeps the list now: nothing is compiled then.
func (t *Compiler) check() bool {
	if t.IsCopy() || t.retired {
		return t.paused || t.retired
	}
	if on := t.Other != nil && t.Other(); on != t.paused {
		t.paused = on
		if !on {
			t.takeOver()
		}
		t.Changed()
	}
	return t.paused
}

// --- when ------------------------------------------------------------------------------

func statusOf(m map[string][3]string) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		out[k] = v[0]
	}
	return out
}

func (t *Compiler) jiraNow() map[string][3]string {
	out := map[string][3]string{}
	for _, i := range t.Issues {
		out[i.Key] = [3]string{i.Status.Name, i.Summary, i.Updated}
	}
	return out
}

func (t *Compiler) readJira() {
	if t.reading || t.OpenTasks == "" {
		return
	}
	t.reading = true
	go func() {
		issues, err := readJira(t.OpenTasks)
		t.Post(func() {
			t.reading = false
			t.jiraAt = time.Now()
			if err != nil {
				t.Error = "Jira: " + err.Error()
			} else {
				t.Issues = issues
				if data, err := json.Marshal(issues); err == nil {
					claude.WriteFile(t.jiraFile(), data, 0o600)
				}
			}
			t.Changed()
			t.Look()
		})
	}()
}

// Look compiles if a source changed, not too often. Called every half minute while it shows.
func (t *Compiler) Look() {
	if t.IsCopy() || t.retired {
		return
	}
	now := time.Now()
	t.readFeed(false)
	if !t.started() {
		return
	}
	if now.Sub(t.jiraAt) > jiraEvery {
		t.readJira()
	}
	if now.Sub(t.linksAt) > notesEvery && !t.busy {
		t.checkLinks()
	}
	if now.Sub(t.titlesAt) > 10*time.Minute && !t.busy {
		t.giveTitles()
	}
	if t.check() || t.busy || now.Before(t.retryAt) || t.reading && t.jiraAt.IsZero() {
		return
	}
	if now.Sub(t.expiredAt) > time.Hour {
		t.expiredAt = now
		t.expire(now)
	}
	done := time.UnixMilli(int64(t.State.Compiled * 1000))
	since := min(now.Sub(t.triedAt), now.Sub(done))
	switch {
	case t.forced && t.reading:
	case t.forced, !t.pokedAt.IsZero() && now.Sub(t.pokedAt) >= answerDelay, t.State.Compiled == 0, t.State.Closed == nil:
		t.compile()
	case since >= notesEvery && (t.notesChanged(now) || !t.jiraAt.IsZero() && t.OpenTasks != "" && !maps.Equal(statusOf(t.jiraNow()), statusOf(t.State.Jira))):
		t.compile()
	case since >= workEvery && !t.looking:
		t.looking = true
		scope := t.Scope()
		go func() {
			new := t.newWork(done, scope)
			t.Post(func() {
				t.looking = false
				if new && !t.busy && !t.check() {
					t.compile()
				}
			})
		}()
	}
}

// started: the list is updated by itself. Without notes of the user's own, only once they asked for
// an update: it costs tokens.
func (t *Compiler) started() bool { return t.Source != "" || t.State.Compiled > 0 || t.forced }

func (t *Compiler) notesChanged(now time.Time) bool {
	st, err := os.Stat(t.Source)
	return err == nil && now.Sub(st.ModTime()) >= notesSettle && (t.State.Notes == nil || read(t.Source) != *t.State.Notes)
}

// --- what the user does ----------------------------------------------------------------

func (t *Compiler) poke() {
	t.pokedAt = time.Now()
	t.After(answerDelay+time.Second, t.Look)
}

// Refresh reads Jira, then compiles.
func (t *Compiler) Refresh() {
	if t.IsCopy() {
		t.tell("Refresh")()
		return
	}
	if t.check() {
		return
	}
	t.retryAt, t.forced = time.Time{}, true
	t.readJira()
	t.Changed()
	t.Look()
}

func (t *Compiler) write(text string) {
	if err := t.keep(text); err != nil {
		t.Error = err.Error()
	}
	t.Changed()
}

// Toggle ticks an item, or unticks it.
func (t *Compiler) Toggle(it *Item, theme string) {
	defer t.tell("Toggle", it, theme)()
	text, ok := toggle(t.Text(), it)
	if !ok {
		t.Changed()
		return
	}
	if it.Done {
		t.forget(it.Text)
	} else {
		e := Entry{Text: it.Text, Theme: theme, At: stamp(time.Now())}
		t.State.Ticked = append(t.State.Ticked, e)
		if t.State.Closed != nil { // else the first compile lists it
			*t.State.Closed = append(*t.State.Closed, e)
		}
	}
	t.save()
	t.write(text)
}

func (t *Compiler) forget(text string) {
	is := func(e Entry) bool { return e.Text == text }
	t.State.Ticked = slices.DeleteFunc(t.State.Ticked, is)
	if t.State.Closed != nil {
		*t.State.Closed = slices.DeleteFunc(*t.State.Closed, is)
	}
}

// Closed is what was finished in the last days, the newest first (not what is still in the
// list, ticked).
func (t *Compiler) Closed() []Entry {
	if t.State.Closed == nil {
		return nil
	}
	since, listed := stamp(time.Now().AddDate(0, 0, -closedDays)), doneTexts(t.Text())
	out := slices.DeleteFunc(slices.Clone(*t.State.Closed), func(e Entry) bool { return e.At < since || listed[e.Text] })
	slices.SortStableFunc(out, func(a, b Entry) int { return b.Time().Compare(a.Time()) })
	return out
}

// Reopen puts a closed thing back on the list.
func (t *Compiler) Reopen(e Entry) {
	defer t.tell("Reopen", e)()
	t.forget(e.Text)
	t.add(e.Text, e.Theme) // Claude puts it back under its theme
}

// Add puts a task at the top; Claude then puts it where it belongs.
func (t *Compiler) Add(text string) {
	defer t.tell("Add", text)()
	t.add(text, "")
}

func (t *Compiler) add(text, theme string) {
	if text = strings.Join(strings.Fields(text), " "); text == "" {
		return
	}
	t.State.Added = append(t.State.Added, Entry{Text: text, Theme: theme, At: stamp(time.Now())})
	t.save()
	t.write("- " + text + "\n\n" + t.Text())
	t.poke()
}

// Settle is for a question that was answered, approved or dismissed.
func (t *Compiler) Settle(q Question, how, said string) {
	defer t.tell("Settle", q, how, said)()
	t.State.Questions = slices.DeleteFunc(t.State.Questions, func(o Question) bool { return o.ID == q.ID })
	t.State.Answers = append(t.State.Answers, answer{q.ID, q.Kind, q.About, q.Text, how, said, stamp(time.Now()), how != "answered"})
	t.save()
	t.Changed()
	if how == "answered" {
		t.poke()
	}
}

func (t *Compiler) CanUndo() bool {
	if t.IsCopy() {
		return t.canUndo
	}
	return !t.busy && !t.paused && len(t.history()) > 0
}

// Undo goes back to the list before the last update.
func (t *Compiler) Undo() {
	if !t.CanUndo() {
		return
	}
	if t.IsCopy() {
		t.tell("Undo")()
		return
	}
	files := t.history()
	last := files[len(files)-1]
	text := read(last)
	if text == "" || os.Remove(last) != nil {
		return
	}
	t.State.Changes = []string{"Went back to the version before the last update"}
	t.save()
	t.write(text)
}

func (t *Compiler) backup(text string) {
	if text == "" || t.IsCopy() {
		return
	}
	claude.WriteFile(filepath.Join(t.dir(), "history", time.Now().Format("2006-01-02 15.04.05.000.md")), []byte(text), 0o600)
	if files := t.history(); len(files) > historyKeep {
		for _, f := range files[:len(files)-historyKeep] {
			os.Remove(f)
		}
	}
}

// --- compiling -------------------------------------------------------------------------

// checkLinks reads the state of the merge requests in the list; "MR open" becomes "MR merged".
func (t *Compiler) checkLinks() {
	t.linksAt = time.Now()
	refs := linksOf(t.Text())
	for _, e := range t.Closed() {
		maps.Copy(refs, linksOf(e.Text))
	}
	if !t.GitLab || t.linking || len(refs) == 0 {
		return
	}
	t.linking = true
	known := map[string]MergeRequest{}
	ask := map[string]bool{}
	for r := range refs {
		if m, ok := t.State.MRs[r]; ok {
			known[r] = m
		}
		ask[r] = known[r].State != "merged" // that is final
	}
	maps.DeleteFunc(ask, func(_ string, on bool) bool { return !on })
	go func() {
		found := readLinks(sorted(ask))
		t.Post(func() {
			t.linking = false
			maps.Copy(known, found) // what couldn't be read stays as it was
			if !maps.Equal(known, t.State.MRs) {
				t.State.MRs = known
				t.save()
			}
			old := t.Text()
			if new := closeMerged(old, known); new != old && !t.busy && !t.check() {
				t.write(new)
			}
			t.Changed()
		})
	}()
}

var nowMark = regexp.MustCompile(` ?\[now: \w+\]`)

func (t *Compiler) compile() {
	poked, start, s := t.pokedAt, time.Now(), &t.State
	t.busy, t.forced, t.Error = true, false, ""
	t.triedAt, t.pokedAt = start, time.Time{}
	since, offsets := time.UnixMilli(int64(s.Compiled*1000)), maps.Clone(s.Offsets)
	if s.Compiled == 0 || s.Closed == nil {
		if first := start.AddDate(0, 0, -firstDays); s.Compiled == 0 || first.Before(since) {
			since = first
		}
		offsets = nil
	}
	source := t.Source
	notes, old := read(source), t.Text()
	head, issues, scope := t.message(notes, old), t.jiraNow(), t.Scope()
	states := map[string]string{}
	for r, m := range s.MRs {
		states[r] = m.State
	}
	used := map[string]bool{}
	for _, a := range s.Answers {
		used[a.ID] = true
	}
	t.Changed()
	go func() {
		work, ends := t.gather(since, offsets, scope)
		work = t.projectLists(scope) + work
		finished := t.finishedText()
		mine, now, mrs := t.myMergeRequests()
		maps.Copy(states, now)
		message := head + "\n\n" + withStates(work, states) + "\n\n" + finished + mine
		said, err := t.ask(message)
		t.Post(func() {
			t.busy = false
			again := false
			if err == nil {
				again, err = t.take(said, message, old, mrs)
			}
			if again || err != nil { // nothing was changed
				if t.pokedAt.IsZero() {
					t.pokedAt = poked
				}
				t.forced = again // start over
				if err != nil {
					t.failed(err)
				}
				t.Changed()
				return
			}
			t.bad = 0
			for i, a := range s.Answers {
				s.Answers[i].Used = a.Used || used[a.ID]
			}
			s.Added = nil // they are in the list now
			maps.Copy(s.Offsets, ends)
			s.Compiled, s.Notes, s.NotesFile, s.Jira = stamp(start), &notes, source, issues
			t.save()
			t.Changed()
			t.checkLinks()
			t.giveTitles()
		})
	}()
}

// failed: an update changed nothing. The next one tries again; an answer that can't be used shows
// as an error only when that goes on.
func (t *Compiler) failed(err error) {
	t.retryAt = time.Now().Add(retry)
	var bad badAnswer
	if errors.As(err, &bad) {
		slog.Warn("To Do: an update could not be used", "err", err)
		if t.bad++; t.bad < badAnswers {
			if t.bad == 1 { // once more, now
				t.forced, t.retryAt = true, time.Time{}
			}
			return
		}
	}
	t.Error = err.Error()
}

// take puts Claude's answer in place. again: the list changed meanwhile (something was ticked,
// or a session wrote it).
func (t *Compiler) take(said, message, old string, mrs []gitlabMR) (again bool, err error) {
	if t.check() {
		return false, errors.New("the other app keeps the list now")
	}
	if t.Text() != old {
		return true, nil
	}
	s := &t.State
	said = oneDash(plainSpaces(said))
	file, whole := part(said, "file")
	if !whole { // only what changed
		edits, ok := part(said, "edits")
		if !ok {
			return false, unusable("Claude's answer had no list in it")
		}
		if file, err = applyEdits(tagged(old, t.Kinds()), edits); err != nil {
			return false, err
		}
	}
	most := 2 // it may lose half of the list; a first sorting out drops more
	if t.unsorted(old) {
		most = 4
	}
	if file, err = checkFile(nowMark.ReplaceAllString(file, ""), old, most); err != nil {
		return false, err
	}
	file, _ = withIDs(file, newID)
	file, kinds := untagged(file)
	file = crossLink(dropUnknownLinks(file, message), mrs)
	ticked := map[string]bool{}
	for _, e := range s.Ticked {
		for _, k := range Key.FindAllString(e.Text, -1) {
			ticked[k] = true
		}
	}
	file = addMissing(file, slices.DeleteFunc(slices.Clone(t.Issues), func(i Issue) bool { return ticked[i.Key] || t.Stage(i) == "done" }))
	s.Changes = nil
	if file == old {
		t.store.as("update", func() { t.keepKinds(kinds) })
	} else {
		t.backup(old)
		var err error
		t.store.as("update", func() {
			if err = t.keep(file); err == nil {
				t.keepKinds(kinds)
			}
		})
		if err != nil {
			return false, err
		}
		changes, _ := part(said, "changes")
		for _, l := range lines(changes) {
			if l = strings.TrimPrefix(strings.TrimSpace(l), "- "); l != "" && len(s.Changes) < 8 {
				s.Changes = append(s.Changes, l)
			}
		}
	}
	known := []Entry{} // not nil: that is before the first compile
	if s.Closed != nil {
		known = *s.Closed
	}
	closed, _ := part(said, "closed")
	known = append(known, parseClosed(closed, known, time.Now())...)
	s.Closed = &known
	past := map[string]bool{}
	for _, a := range s.Answers {
		past[a.ID] = true
	}
	questions, _ := part(said, "questions")
	s.Questions = parseQuestions(questions, past)
	return false, nil
}

var closedRE = regexp.MustCompile(`^[-+\s]*(\d{4}-\d\d-\d\d)\s+(?:([^:]{1,60}):\s+)?(\S.*)$`)

func same(text string) string { return strings.Join(strings.Fields(strings.ToLower(text)), " ") }

// parseClosed reads "2026-12-03 Releases: shop 1.2 to production".
func parseClosed(text string, known []Entry, now time.Time) (out []Entry) {
	have := map[string]bool{}
	for _, e := range known {
		have[same(e.Text)] = true
	}
	for _, line := range lines(text) {
		m := closedRE.FindStringSubmatch(line)
		if m == nil || have[same(m[3])] {
			continue
		}
		day, err := time.ParseInLocation("2006-01-02", m[1], now.Location())
		if err != nil || day.Before(now.AddDate(0, 0, -closedDays-1)) {
			continue
		}
		at := day.Add(12 * time.Hour)
		if at.After(now) {
			at = now
		}
		have[same(m[3])] = true
		out = append(out, Entry{Text: strings.TrimSpace(m[3]), Theme: m[2], At: stamp(at)})
	}
	return out
}

func parseQuestions(text string, past map[string]bool) (out []Question) {
	var raw []json.RawMessage
	json.Unmarshal([]byte(text), &raw)
	for _, r := range raw {
		var q Question
		if json.Unmarshal(r, &q) != nil || strings.TrimSpace(q.Text) == "" || len(out) == maxQuestions {
			continue
		}
		q.Text, q.Prompt = strings.TrimSpace(q.Text), strings.TrimSpace(q.Prompt)
		switch {
		case q.Kind == "run" && q.Prompt != "":
			q.Options = nil
			if q.Label == "" {
				q.Label = "Run"
			}
		case q.Kind == "question":
			q.Prompt, q.Label, q.Options = "", "", q.Options[:min(4, len(q.Options))]
		default:
			continue
		}
		q.ID = fmt.Sprintf("%x", sha1.Sum([]byte(q.Kind+"|"+q.Text)))[:12]
		if !past[q.ID] {
			past[q.ID] = true
			out = append(out, q)
		}
	}
	return out
}

// maxLevel is how many open items one theme, group or task should have right under it at most,
// before they are put in groups; maxThemes is how many themes the list should have.
const (
	maxLevel  = 6
	maxThemes = 8
)

// crowded are the places with too many open items right under them, as lines for Claude:
// "- Shop (9 open items under it)".
func crowded(items []*Item) (out []string) {
	var walk func([]*Item)
	walk = func(items []*Item) {
		for _, it := range items {
			if n := it.Open(); n > maxLevel {
				out = append(out, fmt.Sprintf("- %s (%d open items under it)", it.Name(), n))
			}
			walk(it.Children)
		}
	}
	walk(items)
	return out
}

// tooManyThemes tells Claude to merge themes; "" when there are few enough.
func tooManyThemes(items []*Item) string {
	var names []string
	for _, it := range items {
		if len(it.Children) > 0 {
			names = append(names, it.Name())
		}
	}
	if len(names) <= maxThemes {
		return ""
	}
	return fmt.Sprintf("## Too many themes: %d, at most %d. Merge them into broader ones in this update, each a group there\n\n%s",
		len(names), maxThemes, strings.Join(names, ", "))
}

// unsorted is whether the list is from before tasks had kinds.
func (t *Compiler) unsorted(text string) bool {
	return t.store != nil && len(Parse(text)) > 0 && len(t.store.kinds()) == 0
}

const sortOut = `## The tasks have no kinds yet: sort them out in this update

Go through every task of the file, once, and answer with a complete <file>. Give each its kind. Take out what TESTING below says is no task for the user, and the headings with nothing under them. Take out the "+" lines too. Don't list these under <closed>; say in <changes> how many went.`

func (t *Compiler) message(notes, old string) string {
	s := &t.State
	list := func(entries []Entry) string {
		var out []string
		for _, e := range entries {
			out = append(out, fmt.Sprintf("- %s (%s)", e.line(), e.Time().Format("2006-01-02")))
		}
		return orNone(out)
	}
	if old == "" {
		old = "(empty: make it)"
	}
	if t.Source == "" {
		notes = "(The user keeps no such list. That says nothing about the tasks in the file.)"
	}
	parts := []string{"Now: " + time.Now().Format("Monday 2006-01-02 15:04"),
		"## The file as it is now, its lines numbered for the edits\n\n" + numbered(tagged(old, t.Kinds())),
		"## notes.md, the user's own list\n\n" + notes}
	if t.unsorted(old) {
		parts = append(parts, sortOut)
	}
	items := Parse(old)
	if many := tooManyThemes(items); many != "" {
		parts = append(parts, many)
	}
	if c := crowded(items); len(c) > 0 {
		parts = append(parts, "## Too many open items in one place (more than "+strconv.Itoa(maxLevel)+"): put them in groups there\n\n"+strings.Join(c, "\n"))
	}
	if s.Notes != nil && t.Source != "" && (s.NotesFile == "" || s.NotesFile == t.Source) { // else all of it would be gone or new
		changes := changedLines(*s.Notes, notes)
		if changes == "" {
			changes = "(none)"
		}
		parts = append(parts, "## notes.md, changes since the last update\n\n"+changes)
	}
	closed := s.Ticked
	if s.Closed != nil {
		closed = *s.Closed
	}
	pending := slices.Clone(s.Questions)
	for i := range pending {
		pending[i].ID = ""
	}
	questions, _ := json.Marshal(pending)
	var settled []string
	for _, a := range s.Answers {
		new, said := "", ""
		if !a.Used {
			new = ", NEW"
		}
		if a.Answer != "" {
			said = " → " + a.Answer
		}
		settled = append(settled, fmt.Sprintf("- [%s, %s%s] %s: %s%s", Entry{At: a.At}.Time().Format("2006-01-02"), a.How, new, a.About, a.Text, said))
	}
	parts = append(parts, "## Ticked as done by the user\n\n"+list(s.Ticked),
		"## Added by the user in the to-do app\n\n"+list(s.Added),
		"## Closed already\n\n"+list(closed),
		"## Pending questions\n\n"+string(questions),
		"## Settled questions\n\n"+orNone(settled))
	if t.OpenTasks != "" {
		parts = append(parts, t.jiraText(t.Issues, s.Jira))
	}
	return strings.Join(parts, "\n\n")
}

// askClaude runs a claude without any tools.
// prompt is for the app's list or a project's.
func (t *Compiler) prompt() string {
	text := strings.ReplaceAll(prompt, "{{about}}", t.About)
	if t.Project != "" {
		text = strings.NewReplacer("personal projects (apps, home)", "everything that isn't part of this project",
			"no personal projects", "nothing of other projects").Replace(text)
		text += fmt.Sprintf("\nThis list is for one project, %q, which may well be a personal one. Only its work belongs here.\n", t.Project)
	}
	return text
}

func (t *Compiler) askClaude(message string) (string, error) {
	return t.runClaude(t.Model, t.prompt(), message, timeout)
}

// runClaude asks Claude, without tools, and gives the answer.
func (t *Compiler) runClaude(model, system, message string, timeout time.Duration) (string, error) {
	return claude.Ask(t.Worker(), t.dir(), model, system, message, timeout)
}

// keep saves the list, every line with an ID, and takes it as it is now.
func (t *Compiler) keep(text string) error {
	if t.store == nil {
		return fmt.Errorf("the list has no database")
	}
	text, _ = withIDs(text, newID)
	if err := t.store.save(text); err != nil {
		return fmt.Errorf("the list could not be saved: %w", err)
	}
	kept, err := t.store.load() // as it is kept: the same, tidied
	if err != nil {
		return err
	}
	t.text = kept
	t.version++
	return nil
}
