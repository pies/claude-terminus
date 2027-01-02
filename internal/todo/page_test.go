package todo

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestPage(t *testing.T) {
	c := testOnly(t, "- Podcasts ^aaaa\n  - In the car: ^bbbb\n    - judge the picks | two are left ^cccc\n  - Web version ^gggg\n    + Draw it ^step\n  + Old ^done\n- Shop ^hhhh\n  - Release https://gitlab.com/shop/web/-/merge_requests/12 ^jjjj\n")
	c.SetKind("cccc", Judge)
	c.SetPriority("jjjj", 1)
	c.SetEvent("gggg", time.Now().Add(time.Hour), "", "", "")
	c.store.setOrigin("cccc", Origin{Who: "Ann", Via: "Slack", Link: "https://x.test"})
	p := c.Page(time.Now())
	say := func(parts []PagePart) string {
		var out []string
		for _, a := range parts {
			out = append(out, strings.Repeat(">", a.Depth)+a.Name+" "+strings.Join(a.Tasks, ","))
		}
		return strings.Join(out, "|")
	}
	if s := say(p.Areas); s != "Podcasts gggg|>In the car cccc|Shop jjjj" {
		t.Error(s)
	}
	if s := say(p.Next); s != "First jjjj|To judge cccc|Waiting gggg" {
		t.Error(s)
	}
	k := p.Tasks["cccc"]
	if k.Title != "Judge the picks" || k.Details != "Two are left" || k.Place != "Podcasts: In the car" || !strings.Contains(k.From, "Ann") || k.FromLink == "" {
		t.Errorf("%+v", k)
	}
	if g := p.Tasks["gggg"]; g.Waits == "" || g.Ready || len(g.Steps) != 1 || !g.Steps[0].Done {
		t.Errorf("%+v", g)
	}
	if j := p.Tasks["jjjj"]; j.Title != "Release" || len(j.Links) != 1 || j.Links[0].Name != "web !12" {
		t.Errorf("%+v", j)
	}

	// What its user does is said by IDs.
	do := func(do string, args ...any) error {
		a := Action{Do: do}
		for _, x := range args {
			data, _ := json.Marshal(x)
			a.Args = append(a.Args, data)
		}
		return c.Do(a)
	}
	for _, err := range []error{do("Tick", "jjjj", true), do("Tick", "jjjj", true), do("Tick", "step", false), do("Reword", "cccc", "Judge them | now")} {
		if err != nil {
			t.Error(err)
		}
	}
	p = c.Page(time.Now())
	if _, ok := p.Tasks["jjjj"]; ok || p.Tasks["gggg"].Steps[0].Done || p.Tasks["cccc"].Title != "Judge them" || p.Tasks["cccc"].From == "" {
		t.Errorf("%+v", p.Tasks)
	}
	if e := c.State.Ticked; len(e) != 1 || e[0].Theme != "Shop" {
		t.Errorf("%+v", e)
	}
	if do("Tick", "nope", true) == nil || do("Tick", "", true) == nil || do("Reword", "nope", "x") == nil {
		t.Error("a task that isn't there")
	}
	if text, _, err := c.Work("cccc", "only the first"); err != nil || !strings.Contains(text, "^cccc") || !strings.Contains(text, "Podcasts: In the car") || !strings.HasSuffix(text, "only the first") {
		t.Error(text, err)
	}
}

func TestPageFeed(t *testing.T) {
	c := testOnly(t, "- Shop ^hhhh\n  - Release ^jjjj\n")
	now := time.Now()
	c.store.addFeed([]FeedItem{{Key: "1", Source: "Slack", Title: "Prices", Who: "Ann", At: now}, {Key: "2", Source: "Email", Title: "Hello", At: now}}, now)
	c.store.keepTopics([]sortedTopic{{FeedTopic{"Prices", "Ann asks for prices", true}, []sortedPart{{keys: []string{"1"}}}}}, c.Feed())
	c.feed = nil
	f := c.Page(now).Feed
	if f.Unseen != 2 || len(f.Loose) != 1 || len(f.Topics) != 1 || !f.Topics[0].Needs || f.Topics[0].Parts[0].Items[0].Who != "Ann" || !f.Loose[0].New {
		t.Fatalf("%+v", f)
	}
	if data, _ := json.Marshal(f); !strings.Contains(string(data), `"key":"2"`) || !strings.Contains(string(data), `"new":true`) {
		t.Error(string(data))
	}
	if err := c.TaskOfFeed("Prices", "Ann asks", []string{"1"}); err != nil {
		t.Error(err)
	}
	p := c.Page(now)
	if len(p.Feed.Topics) != 0 || !slices.ContainsFunc(p.Areas, func(a PagePart) bool { return a.Key == "loose" && len(a.Tasks) == 1 }) {
		t.Errorf("%+v", p)
	}
	if c.TaskOfFeed("Prices", "", []string{"1"}) == nil {
		t.Error("made twice")
	}
}

func testOnly(t *testing.T, text string) *Compiler {
	c, _, _ := testList(t, text)
	return c
}

// TestPageMore: questions, checks, what a task waits for, moving it, and closed tasks.
func TestPageMore(t *testing.T) {
	c := testOnly(t, "- Podcasts ^aaaa\n  - Judge the picks ^cccc\n- Shop ^hhhh\n  - Release ^jjjj\n")
	do := func(do string, args ...any) error {
		a := Action{Do: do}
		for _, x := range args {
			data, _ := json.Marshal(x)
			a.Args = append(a.Args, data)
		}
		return c.Do(a)
	}
	c.State.Questions = []Question{{ID: "q1", Kind: "question", Text: "Which one?", Options: []string{"A", "B"}}, {ID: "q2", Kind: "run", Text: "Is it out?", Label: "Look", Prompt: "Look it up"}}
	c.State.Checks = []Check{{Question: Question{ID: "q3", Text: "Was it?"}, Session: "s", State: "done", Result: "Yes"}, {Question: Question{ID: eventID + "cccc"}, State: "done"}}
	p := c.Page(time.Now())
	if len(p.Asks) != 2 || p.Asks[0].Told != "" || !strings.HasPrefix(p.Asks[1].Told, "Look it up") || len(p.Checks) != 1 || p.Checks[0].Result != "Yes" || strings.Join(p.Places, "|") != "Podcasts|Shop" {
		t.Errorf("%+v", p)
	}
	if err := do("Answer", "q1", "answered", "A"); err != nil || len(c.State.Questions) != 1 || c.State.Answers[0].Answer != "A" {
		t.Error(err, c.State)
	}
	if do("Answer", "q1", "answered", "A") == nil || do("MoveTask", "cccc", "Nowhere") == nil || do("Wait", "cccc", PageWait{When: "soon"}) == nil || do("Wait", "gone", PageWait{}) == nil {
		t.Error("no error")
	}
	if err := do("MoveTask", "cccc", "Shop"); err != nil {
		t.Error(err)
	}
	if err := do("Wait", "cccc", PageWait{When: "2099-01-02 09:30", After: "jjjj"}); err != nil {
		t.Error(err)
	}
	p = c.Page(time.Now())
	if k := p.Tasks["cccc"]; k.Place != "Shop" || k.Wait == nil || *k.Wait != (PageWait{When: "2099-01-02 09:30", After: "jjjj"}) || !strings.Contains(k.Waits, "2 Jan 09:30") {
		t.Errorf("%+v %+v", p.Tasks["cccc"], k.Wait)
	}
	if err := do("Wait", "cccc", PageWait{}); err != nil || c.Page(time.Now()).Tasks["cccc"].Wait != nil {
		t.Error("still waits", err)
	}
	c.State.Closed = &[]Entry{{Text: "Old one", Theme: "Shop", At: stamp(time.Now())}}
	if p = c.Page(time.Now()); len(p.Closed) != 1 {
		t.Fatalf("%+v", p.Closed)
	}
	if err := do("Reopen", p.Closed[0]); err != nil || len(c.Page(time.Now()).Closed) != 0 {
		t.Error("not put back", err)
	}
}
