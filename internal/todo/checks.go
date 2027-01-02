package todo

import (
	"regexp"
	"slices"
	"strings"
	"time"
)

// Check is a question that a session looks into. It stays, with what was found, until it is
// dismissed.
type Check struct {
	Question
	Session string  `json:"session"`
	State   string  `json:"state"`  // running, waiting (for the user), done or failed
	Result  string  `json:"result"` // what was found, what it waits for, or why it failed
	At      float64 `json:"at"`
	Asks    bool    `json:"asks,omitempty"` // it waits for a permission
}

func (c *Check) Over() bool { return c.State == "done" || c.State == "failed" }

// Hidden: the app's own checks of whether a task is done show under the task once they are over.
func (c *Check) Hidden() bool { return (c.IsResolve() || c.IsEvent()) && c.State == "done" }

// CheckMode is the permission mode of a check's session: nobody is there to answer it, and one
// that waits for an answer can wait for hours. What it is told keeps it to looking.
const CheckMode = "auto"

// Told is what a check's session is told.
func (q *Question) Told() string {
	return q.Prompt + "\n\n" + LookOnly + " End your last message with a line that starts with “Result:” and says in one to three short, plain sentences what you found."
}

// Check is the one that a session does, or nil.
func (t *Compiler) Check(session string) *Check {
	if i := slices.IndexFunc(t.State.Checks, func(c Check) bool { return c.Session == session }); i >= 0 {
		return &t.State.Checks[i]
	}
	return nil
}

// StartCheck is called when a session starts with a question, also once more with one that
// failed.
func (t *Compiler) StartCheck(q Question, session string) {
	t.State.Checks = slices.DeleteFunc(t.State.Checks, func(c Check) bool { return c.ID == q.ID })
	t.State.Checks = append(t.State.Checks, Check{Question: q, Session: session, State: "running", At: stamp(time.Now())})
	t.State.Answers = slices.DeleteFunc(t.State.Answers, func(a answer) bool { return a.ID == q.ID })
	t.Settle(q, "approved, a session checks it", "")
}

// SetCheck says how it goes. What was found goes into the next update of the list.
func (t *Compiler) SetCheck(session, state, result string) {
	c := t.Check(session)
	if c == nil || c.Over() || c.State == state && c.Result == result {
		return
	}
	c.State, c.Result, c.At = state, result, stamp(time.Now())
	if state == "done" {
		t.resolved(c)
		if e, ok := t.eventResult(c); ok && t.OnEvent != nil {
			t.OnEvent(e)
		}
	}
	for i := range t.State.Answers {
		if a := &t.State.Answers[i]; a.ID == c.ID && state == "done" {
			a.How, a.Answer, a.At, a.Used = "checked by a session", result, c.At, false
			t.poke()
		}
	}
	t.save()
	t.Changed()
}

func (t *Compiler) DropCheck(session string) {
	defer t.tell("DropCheck", session)()
	if c := t.Check(session); c != nil && !c.Over() && t.End != nil {
		t.End(session)
	}
	t.State.Checks = slices.DeleteFunc(t.State.Checks, func(c Check) bool { return c.Session == session })
	t.save()
	t.Changed()
}

// endChecks is for those that ran when the app ended.
func (t *Compiler) endChecks() {
	for i := range t.State.Checks {
		if c := &t.State.Checks[i]; !c.Over() {
			c.State, c.Result = "failed", "It was stopped before it was done."
		}
	}
}

var resultRE = regexp.MustCompile(`(?im)^[\s*_#>-]*result[*_]*:[*_]*[ \t]*`)

// ShortResult is the short version of what a session answered last.
func ShortResult(text string) string {
	if found := resultRE.FindAllStringIndex(text, -1); found != nil {
		if short := strings.TrimSpace(text[found[len(found)-1][1]:]); short != "" {
			return clip(short, 700)
		}
	}
	// Without one: its last paragraph, which mostly sums it up.
	parts := strings.Split(strings.TrimSpace(text), "\n\n")
	return clip(strings.TrimSpace(parts[len(parts)-1]), 400)
}
