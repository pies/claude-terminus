package todo

import (
	"crypto/sha1"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"claude-terminus/internal/claude"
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
}

func stamp(t time.Time) float64 { return float64(t.UnixMilli()) / 1000 }

func (e Entry) Time() time.Time { return time.UnixMilli(int64(e.At * 1000)) }
func (e Entry) line() string {
	theme := ""
	if e.Theme != "" {
		theme = e.Theme + ": "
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
	Ticked    []Entry                 `json:"ticked"`
	Added     []Entry                 `json:"added"`
	Closed    *[]Entry                `json:"closed,omitempty"` // nil before the first compile
	Answers   []answer                `json:"answers"`
	Questions []Question              `json:"questions"`
	Checks    []Check                 `json:"checks,omitempty"`
	Changes   []string                `json:"changes"`
	Collapsed []string                `json:"collapsed"`
	HideDone  bool                    `json:"hide_done"`
	Offsets   map[string]int64        `json:"offsets"`
	Jira      map[string][3]string    `json:"jira"` // status, summary, updated
	MRs       map[string]MergeRequest `json:"mrs"`
	Compiled  float64                 `json:"compiled_at,omitempty"`
	Notes     *string                 `json:"notes,omitempty"`      // the user's list then
	Sources   map[string][]string     `json:"sources,omitempty"`    // the sessions an item came from, by its text
	Sort      string                  `json:"sort,omitempty"`       // how the tab sorts it: latest, oldest, relevant, smallest, biggest; "": as Claude ranks it
	Seen      map[string]float64      `json:"seen,omitempty"`       // when each item was first seen, by its text
	SeenText  map[string]string       `json:"seen_text,omitempty"`  // the text of the items in Seen known by ID
	SeenDated bool                    `json:"seen_dated,omitempty"` // the history dated them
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
	Sources bool        // the updates note the sessions each item came from (behind a flag for now)
	Other   func() bool // whether the other app keeps the list now
	ask     func(message string) (string, error)

	busy, forced, paused, looking, linking, reading, titling bool
	titlesAt                                                 time.Time // when long tasks were last given titles
	jiraAt, linksAt, retryAt, triedAt, pokedAt               time.Time
}

func NewCompiler(c *Config) *Compiler {
	t := &Compiler{Config: c}
	t.ask = t.askClaude
	t.moveOld()
	claude.ReadJSON(t.stateFile(), &t.State)
	t.takeOver()
	t.endChecks()
	if t.State.Offsets == nil {
		t.State.Offsets = map[string]int64{}
	}
	claude.ReadJSON(t.jiraFile(), &t.Issues)
	return t
}

func dir() string { return filepath.Join(claude.StateHome(), "claude-terminus", "todo") }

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

// takeOver goes on from the other app's state, if that is newer.
func (t *Compiler) takeOver() {
	var other State
	if t.Import != "" && claude.ReadJSON(t.Import, &other) && other.Compiled > t.State.Compiled {
		other.Checks = t.State.Checks
		other.Sort = t.State.Sort
		other.Collapsed, other.HideDone = t.State.Collapsed, t.State.HideDone || t.State.Compiled == 0 && other.HideDone
		t.State = other
	}
}

func (t *Compiler) save() {
	s, old := &t.State, stamp(time.Now().AddDate(0, 0, -rememberDays))
	if s.Closed != nil {
		recent := stamp(time.Now().AddDate(0, 0, -closedDays-7))
		*s.Closed = slices.DeleteFunc(*s.Closed, func(e Entry) bool { return e.At < recent })
	}
	for _, list := range []*[]Entry{&s.Ticked, &s.Added} {
		*list = slices.DeleteFunc(*list, func(e Entry) bool { return e.At < old })
	}
	s.Answers = slices.DeleteFunc(s.Answers, func(a answer) bool { return a.At < old })
	data, err := json.Marshal(s)
	if err == nil {
		err = claude.WriteFile(t.stateFile(), data, 0o600)
	}
	if err != nil {
		t.Error = "its state could not be saved: " + err.Error()
	}
}

func (t *Compiler) SaveView() { t.save(); t.Changed() }

// Text is the list as it is now.
func (t *Compiler) Text() string { return read(t.Target) }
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
	now := time.Now()
	if now.Sub(t.jiraAt) > jiraEvery {
		t.readJira()
	}
	if now.Sub(t.linksAt) > notesEvery && !t.busy {
		t.checkLinks()
	}
	if text := t.Text(); !t.busy && !t.check() && text != "" {
		if withID, changed := withIDs(text, newID); changed { // lines another session added
			t.write(withID)
		}
	}
	if now.Sub(t.titlesAt) > 10*time.Minute && !t.busy {
		t.giveTitles()
	}
	if t.check() || t.busy || now.Before(t.retryAt) || t.reading && t.jiraAt.IsZero() {
		return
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
	if t.check() {
		return
	}
	t.retryAt, t.forced = time.Time{}, true
	t.readJira()
	t.Changed()
	t.Look()
}

func (t *Compiler) write(text string) {
	text, _ = withIDs(text, newID)
	if err := claude.WriteFile(t.Target, []byte(text), 0o644); err != nil {
		t.Error = err.Error()
	}
	t.Changed()
}

// Toggle ticks an item, or unticks it.
func (t *Compiler) Toggle(it *Item, theme string) {
	text, ok := toggle(t.Text(), it)
	if !ok {
		t.Changed()
		return
	}
	if it.Done {
		t.forget(it.Text)
	} else {
		e := Entry{it.Text, theme, stamp(time.Now())}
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
	t.forget(e.Text)
	t.Add(e.Text)
}

// Add puts a task at the top; Claude then puts it where it belongs.
func (t *Compiler) Add(text string) {
	if text = strings.Join(strings.Fields(text), " "); text == "" {
		return
	}
	t.State.Added = append(t.State.Added, Entry{Text: text, At: stamp(time.Now())})
	t.save()
	t.write("- " + text + "\n\n" + t.Text())
	t.poke()
}

// Settle is for a question that was answered, approved or dismissed.
func (t *Compiler) Settle(q Question, how, said string) {
	t.State.Questions = slices.DeleteFunc(t.State.Questions, func(o Question) bool { return o.ID == q.ID })
	t.State.Answers = append(t.State.Answers, answer{q.ID, q.Kind, q.About, q.Text, how, said, stamp(time.Now()), how != "answered"})
	t.save()
	t.Changed()
	if how == "answered" {
		t.poke()
	}
}

func (t *Compiler) CanUndo() bool { return !t.busy && !t.paused && len(t.history()) > 0 }

// Undo goes back to the list before the last update.
func (t *Compiler) Undo() {
	if !t.CanUndo() {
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
	if text == "" {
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
	notes, old := read(t.Source), t.Text()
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
		mine, now := t.myMergeRequests()
		maps.Copy(states, now)
		message := head + "\n\n" + withStates(work, states) + "\n\n" + finished + mine
		said, err := t.ask(message)
		t.Post(func() {
			t.busy = false
			again := false
			if err == nil {
				again, err = t.take(said, message, old)
			}
			if again || err != nil { // nothing was changed
				if t.pokedAt.IsZero() {
					t.pokedAt = poked
				}
				t.forced = again // start over
				if err != nil {
					t.Error, t.retryAt = err.Error(), time.Now().Add(retry)
				}
				t.Changed()
				return
			}
			for i, a := range s.Answers {
				s.Answers[i].Used = a.Used || used[a.ID]
			}
			s.Added = nil // they are in the list now
			maps.Copy(s.Offsets, ends)
			s.Compiled, s.Notes, s.Jira = stamp(start), &notes, issues
			t.save()
			t.Changed()
			t.checkLinks()
			t.giveTitles()
		})
	}()
}

// take puts Claude's answer in place. again: the list changed meanwhile (something was ticked,
// or a session wrote it).
func (t *Compiler) take(said, message, old string) (again bool, err error) {
	if t.check() {
		return false, errors.New("the other app keeps the list now")
	}
	if t.Text() != old {
		return true, nil
	}
	s := &t.State
	file, whole := part(said, "file")
	if !whole { // only what changed
		edits, ok := part(said, "edits")
		if !ok {
			return false, errors.New("Claude's answer had no list in it")
		}
		if file, err = applyEdits(old, edits); err != nil {
			return false, err
		}
	}
	if file, err = checkFile(nowMark.ReplaceAllString(file, ""), old); err != nil {
		return false, err
	}
	order, _ := part(said, "order")
	file = dropUnknownLinks(sortThemes(file, order), message)
	ticked := map[string]bool{}
	for _, e := range s.Ticked {
		for _, k := range Key.FindAllString(e.Text, -1) {
			ticked[k] = true
		}
	}
	file = addMissing(file, slices.DeleteFunc(slices.Clone(t.Issues), func(i Issue) bool { return ticked[i.Key] || t.Stage(i) == "done" }))
	s.Changes = nil
	if file != old {
		t.backup(old)
		file, _ = withIDs(file, newID)
		if err := claude.WriteFile(t.Target, []byte(file), 0o644); err != nil {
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
	sources, _ := part(said, "sources")
	s.takeSources(sources, file)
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
		out = append(out, Entry{strings.TrimSpace(m[3]), m[2], stamp(at)})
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
	parts := []string{"Now: " + time.Now().Format("Monday 2006-01-02 15:04"),
		"## notes-claude.md, the current file, its lines numbered for the edits\n\n" + numbered(old),
		"## notes.md, the user's own list\n\n" + notes}
	if s.Notes != nil {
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
	if !t.Sources {
		if a, b, ok := strings.Cut(text, "<sources>"); ok {
			_, after, _ := strings.Cut(b, "</sources>\n")
			text = strings.Replace(a+after, "exactly six parts", "exactly five parts", 1)
		}
	}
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
	words := []string{"exec", "claude", "-p", "--model", claude.ShellQuote(model), "--output-format", "json", "--no-session-persistence",
		"--tools", "''", "--strict-mcp-config", "--disable-slash-commands",
		"--system-prompt", claude.ShellQuote(system)}
	cmd := exec.Command(claude.Shell(), "-lc", strings.Join(words, " "))
	cmd.Dir = t.dir()
	if err := os.MkdirAll(cmd.Dir, 0o700); err != nil {
		return "", err
	}
	cmd.Env = append(os.Environ(), claude.AccountEnv(t.Account())...)
	cmd.Stdin = strings.NewReader(message)
	cmd.WaitDelay = time.Second
	timer := time.AfterFunc(timeout, func() { cmd.Process.Kill() })
	defer timer.Stop()
	out, err := cmd.Output()
	var r struct {
		Result  string `json:"result"`
		IsError bool   `json:"is_error"`
	}
	if i := strings.Index(string(out), "{"); i >= 0 && json.Unmarshal(out[i:], &r) == nil {
		if r.IsError || r.Result == "" {
			return "", fmt.Errorf("%.300s", "Claude: "+r.Result)
		}
		return r.Result, nil
	}
	text := strings.TrimSpace(string(out))
	if e := (*exec.ExitError)(nil); errors.As(err, &e) && len(e.Stderr) > 0 {
		text = strings.TrimSpace(string(e.Stderr))
	}
	if text == "" {
		text = "claude gave no answer"
	}
	return "", fmt.Errorf("%.300s", text)
}
