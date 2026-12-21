package todo

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestTags(t *testing.T) {
	list := "- Shop ^aaaa\n  - Pick the icon | two drafts ^bbbb\n  - Issue #judge to fix it ^cccc"
	with := tagged(list, map[string]string{"bbbb": Judge})
	if !strings.Contains(with, "two drafts #judge ^bbbb") {
		t.Fatal(with)
	}
	text, kinds := untagged("- Shop ^aaaa\n  - Pick the icon | two drafts #judge ^bbbb\n  - Logo #later #todo ^cccc")
	if text != "- Shop ^aaaa\n  - Pick the icon | two drafts ^bbbb\n  - Logo ^cccc" || len(kinds) != 1 || kinds["bbbb"] != Judge {
		t.Errorf("%q %v", text, kinds)
	}
}

func TestParseKind(t *testing.T) {
	for in, want := range map[string]string{"": "", "todo": "", "To do": "", "#judge": "judge", "Later": "later"} {
		if got, err := ParseKind(in); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	if _, err := ParseKind("urgent"); err == nil {
		t.Error("not a kind")
	}
}

// Claude's answer gives kinds, keeps those it doesn't touch, and takes them away.
func TestTakeKinds(t *testing.T) {
	c, _, _ := testList(t, "- Shop\n  - Icon\n  - Logo\n  - Totals\n")
	shop := Parse(c.Text())[0]
	icon, logo, totals := shop.Children[0].ID, shop.Children[1].ID, shop.Children[2].ID
	c.SetKind(logo, Later)
	c.SetKind(totals, Waiting)
	if msg := c.message("", c.Text()); !strings.Contains(msg, "Logo #later ^"+logo) {
		t.Errorf("Claude doesn't see the kinds:\n%s", msg)
	}
	said := "<edits>\nL2 =   - Icon | pick one #judge ^" + icon + "\nL4 =   - Totals ^" + totals + "\nL4 +   - Answer Ann #reply\n</edits><changes>none</changes><closed>none</closed><questions>[]</questions>"
	if again, err := c.take(said, "", c.Text(), nil); again || err != nil {
		t.Fatal(again, err)
	}
	if strings.Contains(c.Text(), "#") {
		t.Errorf("tags in the list: %s", c.Text())
	}
	kinds, ann := c.Kinds(), Parse(c.Text())[0].Children[3]
	if kinds[icon] != Judge || kinds[logo] != Later || kinds[totals] != ToDo || kinds[ann.ID] != Reply || ann.Text != "Answer Ann" {
		t.Errorf("%v\n%s", kinds, c.Text())
	}
}

func TestSortOutOnce(t *testing.T) {
	c, _, _ := testList(t, "- Shop\n  - Icon\n")
	if !strings.Contains(c.message("", c.Text()), "no kinds yet") {
		t.Error("a list without kinds isn't sorted out")
	}
	c.SetKind(Parse(c.Text())[0].Children[0].ID, Judge)
	if strings.Contains(c.message("", c.Text()), "no kinds yet") {
		t.Error("it is sorted out again")
	}
}

func TestExpire(t *testing.T) {
	c, _, _ := testList(t, "- Shop\n  - Look:\n    - Judge the icon\n  - Fix totals\n")
	c.State.Closed = &[]Entry{}
	icon := Parse(c.Text())[0].Children[0].Children[0].ID
	c.SetKind(icon, Judge)
	c.expire(time.Now().AddDate(0, 0, tryDays-1))
	if !strings.Contains(c.Text(), "Judge the icon") {
		t.Fatal("too early")
	}
	c.expire(time.Now().AddDate(0, 0, tryDays+1))
	if strings.Contains(c.Text(), "Judge") || strings.Contains(c.Text(), "Look:") || !strings.Contains(c.Text(), "Fix totals") {
		t.Fatalf("not closed, or its group is left: %s", c.Text())
	}
	closed := c.Closed()
	if len(closed) != 1 || closed[0].How != "not tried" || closed[0].Theme != "Shop" || !strings.Contains(closed[0].line(), "not tried: closed, not done") {
		t.Errorf("%+v", closed)
	}
	c.Reopen(closed[0])
	if !strings.Contains(c.Text(), "- Judge the icon ^") || len(c.State.Ticked) != 0 {
		t.Errorf("not back: %s", c.Text())
	}
}

func TestStale(t *testing.T) {
	c, _, _ := testList(t, "- Shop\n  - Old idea\n  - Older idea\n  - Fix it - ABC-1\n  - Wait for Ann\n")
	c.State.Closed = &[]Entry{}
	it := Parse(c.Text())[0].Children
	c.SetKind(it[3].ID, Waiting)
	if len(c.Stale(time.Now())) != 0 {
		t.Fatal("nothing is old yet")
	}
	later := time.Now().AddDate(0, 0, staleDays+1)
	c.store.db.Exec(`INSERT INTO history (item, at, who, what) VALUES (?, ?, 'update', 'moved under “X”')`, it[0].ID, later.UnixMilli())
	for _, i := range it {
		c.store.db.Exec(`INSERT INTO history (item, at, who, what) VALUES (?, ?, 'update', 'added: x')`, i.ID, time.Now().UnixMilli())
	}
	got := c.Stale(later)
	if len(got) != 2 { // not Jira's, and not what waits
		t.Fatalf("%+v", got)
	}
	c.SettleStale(got, map[string]bool{it[0].ID: true})
	if !strings.Contains(c.Text(), "Old idea") || strings.Contains(c.Text(), "Older idea") {
		t.Errorf("%s", c.Text())
	}
	if closed := c.Closed(); len(closed) != 1 || closed[0].How != "dropped" || closed[0].Theme != "Shop" {
		t.Errorf("%+v", closed)
	}
	if len(c.Stale(time.Now().Add(time.Hour))) != 0 {
		t.Error("asked again at once")
	}
}

const grouped = "- Podcasts\n  - In the car:\n    - Picks\n  - Web\n    - Sign in\n\n- Shop\n  - In the car:\n    - Radio\n"

func TestPlaces(t *testing.T) {
	want := []string{"Podcasts", "Podcasts: In the car", "Shop", "Shop: In the car"}
	if got := Places(grouped, ""); !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	got, ok := addTo(grouped, "shop: in the car", "Song")
	if !ok || !strings.HasSuffix(got, "    - Radio\n    - Song\n") {
		t.Errorf("%s", got)
	}
	if got, ok := addTo(grouped, "In the car:", "Song"); !ok || !strings.Contains(got, "    - Picks\n    - Song\n  - Web") {
		t.Errorf("%s", got)
	}
	if _, ok := addTo(grouped, "Web", "x"); ok {
		t.Error("a task is no place")
	}
}

func TestGroups(t *testing.T) {
	items := Parse(grouped)
	if g := items[0].Children[0]; !g.Group() || g.Name() != "In the car" || items[0].Children[1].Group() {
		t.Error("wrong groups")
	}
	if items[0].OpenTasks() != 2 || OpenCount(items) != 3 {
		t.Error(items[0].OpenTasks(), OpenCount(items))
	}
	// A group that an update leaves empty goes.
	old := "- Shop\n  - Fixes: ^aaaa\n    - one ^bbbb\n  - two ^cccc\n"
	if got, err := checkFile("- Shop\n  - Fixes: ^aaaa\n  - two ^cccc\n", old, 2); err != nil || strings.Contains(got, "Fixes") {
		t.Errorf("%v %s", err, got)
	}
}

func TestTooManyThemes(t *testing.T) {
	list := ""
	for _, n := range strings.Split("ABCDEFGHI", "") {
		list += "- " + n + "\n  - task\n\n"
	}
	if got := tooManyThemes(Parse(list)); !strings.Contains(got, "Too many themes: 9, at most 8") || !strings.HasSuffix(got, "A, B, C, D, E, F, G, H, I") {
		t.Error(got)
	}
	if tooManyThemes(Parse(grouped)) != "" {
		t.Error("two are fine")
	}
}
