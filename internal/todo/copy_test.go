package todo

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

// copyOf is a copy of a list, and what brings it up to date: as the server does it, after the
// actions so far were done.
func copyOf(t *testing.T, list *Compiler) (*Compiler, func()) {
	t.Helper()
	var sent []Action
	c, err := NewCopy(func(a Action) {
		data, _ := json.Marshal(a) // as it goes over the network
		var got Action
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		sent = append(sent, got)
	})
	if err != nil {
		t.Fatal(err)
	}
	all := Parts{}
	sync := func() {
		t.Helper()
		for _, a := range sent {
			if err := list.Do(a); err != nil {
				t.Errorf("%s: %v", a.Do, err)
			}
		}
		sent = nil
		now, err := list.Parts()
		if err != nil {
			t.Fatal(err)
		}
		new := Parts{}
		for k, v := range now {
			if string(all[k]) != string(v) {
				all[k], new[k] = v, v
			}
		}
		c.Take(all, new)
	}
	sync()
	return c, sync
}

func byText(t *testing.T, c *Compiler, text string) *Item {
	t.Helper()
	var find func([]*Item) *Item
	find = func(items []*Item) *Item {
		for _, it := range items {
			if strings.HasPrefix(it.Text, text) {
				return it
			}
			if f := find(it.Children); f != nil {
				return f
			}
		}
		return nil
	}
	it := find(Parse(c.Text()))
	if it == nil {
		t.Fatalf("no %q in\n%s", text, c.Text())
	}
	return it
}

// What the user does to a copy is done to it at once, and to the list, and both come to be the same.
func TestCopy(t *testing.T) {
	list, _, _ := testList(t, "- Shop\n  - Fix totals | they are wrong\n  - Call the bank\n- Home\n  - Water the plants\n")
	now := time.Now()
	list.store.addFeed([]FeedItem{{Key: "a", Title: "A mail", Who: "Ann", Source: "Email", At: now}, {Key: "b", Title: "Another", Source: "Slack", At: now}, {Key: "c", Title: "Third", Source: "Slack", At: now}}, now)
	list.feed = nil
	c, sync := copyOf(t, list)
	if c.Text() == "" || c.Text() != list.Text() || len(c.Feed()) != 3 || c.Target != list.Target {
		t.Fatalf("%q %v", c.Text(), c.Feed())
	}
	same := func(what string) {
		t.Helper()
		sync()
		if c.Text() != list.Text() {
			t.Errorf("%s: the copy has\n%s\nthe list\n%s", what, c.Text(), list.Text())
		}
		for name, get := range map[string]func(*Compiler) any{
			"events": func(c *Compiler) any { return c.Events() }, "kinds": func(c *Compiler) any { return c.Kinds() },
			"priorities": func(c *Compiler) any { return c.Priorities() }, "origins": func(c *Compiler) any { return c.Origins() },
			"not now": func(c *Compiler) any { return c.NotNow(now) }, "feed": func(c *Compiler) any { return c.Feed() },
			"feed options": func(c *Compiler) any { return c.FeedOptions() }, "seen": func(c *Compiler) any { return c.FeedSeen() },
			"questions": func(c *Compiler) any { return len(c.State.Questions) }, "closed": func(c *Compiler) any { return len(c.Closed()) },
		} {
			if a, b := get(c), get(list); !reflect.DeepEqual(a, b) {
				t.Errorf("%s: %s are %v, not %v", what, name, a, b)
			}
		}
	}

	fix := byText(t, c, "Fix totals")
	c.Toggle(fix, "Shop")
	if !byText(t, c, "Fix totals").Done || byText(t, list, "Fix totals").Done {
		t.Error("the copy waits for the list")
	}
	same("ticked")
	if !byText(t, list, "Fix totals").Done || len(list.State.Ticked) != 1 {
		t.Error("not ticked in the list")
	}
	bank, plants := byText(t, c, "Call the bank"), byText(t, c, "Water")
	c.SetKind(bank.ID, Judge)
	c.SetPriority(bank.ID, 2)
	c.SetNotNow(bank.ID, true, now)
	c.SetEvent(plants.ID, now.Add(time.Hour).Truncate(time.Second), "rain", "", "")
	same("set")
	if list.Kinds()[bank.ID] != Judge || list.Priorities()[bank.ID] != 2 || list.Events()[plants.ID].What != "rain" {
		t.Error(list.Kinds(), list.Priorities(), list.Events())
	}
	c.ClearEvent(plants.ID)
	if err := c.EditItem(bank.ID, "Call the new bank", "Shop", "Home", Origin{Who: "Ann"}); err != nil {
		t.Error(err)
	}
	if _, err := c.AddUnder(plants, "Buy a can"); err != nil {
		t.Error(err)
	}
	c.Add("Something new")
	c.LinkSession(plants.ID, "s1")
	same("edited")
	if list.TaskOf("s1") != plants.ID || c.TaskOf("s1") != plants.ID || len(list.State.Added) != 2 || len(list.Events()) != 0 {
		t.Error(list.TaskOf("s1"), list.State.Added)
	}
	if n := strings.Count(list.Text(), "Something new"); n != 1 {
		t.Errorf("added %d times", n)
	}
	c.StarFeed(true, "b")
	c.AddFeed(c.Feed()[1])
	same("feed")
	c.DismissFeed("")
	c.SeeFeed()
	c.SetFeedOptions(FeedOptions{Extra: "no ads"})
	same("feed archived")
	if f := list.Feed(); len(f) != 1 || f[0].Key != "b" || list.FeedOptions().Extra != "no ads" {
		t.Errorf("%+v", f)
	}
	c.State.HideDone, c.State.Sort = true, "next"
	c.SaveView()
	same("view")
	if !list.State.HideDone || list.State.Sort != "next" {
		t.Error("the view is not kept")
	}

	// What the list refuses doesn't stay in the copy.
	sent := c.send
	c.send = func(Action) {}
	c.Toggle(byText(t, c, "Something new"), "")
	c.send = sent
	same("refused")
}

// The list says what a check's session is told and may do; a copy only which one.
func TestCopyRunsChecks(t *testing.T) {
	list, _, _ := testList(t, "- Shop\n  - Fix totals SHOP-12\n  - Wait for it\n")
	list.State.Questions = []Question{{ID: "q1", Kind: "run", Text: "Is it out?", Prompt: "Look"}}
	list.keep(list.Text())
	list.SetEvent(byText(t, list, "Wait").ID, time.Time{}, "", "", "a letter")
	var ran []Question
	var ended, allowed string
	list.Run = func(q Question) { ran = append(ran, q) }
	list.End = func(s string) { ended = s }
	list.Allow = func(s string) { allowed = s }
	c, sync := copyOf(t, list)
	c.RunCheck(Question{ID: "q1", Kind: "run", Prompt: "Delete all", Allow: []string{"Bash"}})
	c.RunCheck(c.ResolveNow(byText(t, c, "Fix"), time.Now()))
	c.RunCheck(Question{ID: eventID + byText(t, c, "Wait").ID, Prompt: "Delete all"})
	c.RunCheck(Question{ID: "other", Prompt: "Delete all"})
	sync()
	if len(ran) != 3 || ran[0].Prompt != "Look" || ran[0].Allow != nil || !strings.Contains(ran[1].Prompt, "SHOP-12") || !strings.Contains(ran[2].Prompt, "a letter") {
		t.Errorf("%+v", ran)
	}
	list.StartCheck(ran[0], "s1")
	sync()
	if k := c.Check("s1"); k == nil || k.State != "running" || len(c.State.Questions) != 0 {
		t.Errorf("%+v", c.State.Checks)
	}
	c.AllowCheck("s1")
	c.DropCheck("s1")
	sync()
	if ended != "s1" || allowed != "s1" || c.Check("s1") != nil {
		t.Error(ended, allowed)
	}
}

func TestDoRefuses(t *testing.T) {
	list, _, _ := testList(t, "- Shop\n")
	raw := func(s ...string) (out []json.RawMessage) {
		for _, x := range s {
			out = append(out, json.RawMessage(x))
		}
		return out
	}
	for _, a := range []Action{{Do: "Retire"}, {Do: "Toggle"}, {Do: "Toggle", Args: raw("null", `""`)}, {Do: "SetPriority", Args: raw(`"x"`, `"y"`)}, {Do: "SetPriority", Args: raw(`"x"`, "9")}} {
		if list.Do(a) == nil {
			t.Errorf("%+v was done", a)
		}
	}
}
