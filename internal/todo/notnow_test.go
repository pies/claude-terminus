package todo

import (
	"testing"
	"time"
)

func TestNotNow(t *testing.T) {
	c, _, _ := testList(t, "- Shop\n  - Icon\n  - Logo\n")
	shop := Parse(c.Text())[0]
	icon, logo := shop.Children[0].ID, shop.Children[1].ID
	at := func(day, hour int) time.Time { return time.Date(2026, 12, day, hour, 0, 0, 0, time.Local) }
	for _, id := range []string{icon, logo} {
		if err := c.SetNotNow(id, true, at(21, 22)); err != nil {
			t.Fatal(err)
		}
	}
	if got := c.NotNow(at(22, 3)); !got[icon] || !got[logo] {
		t.Errorf("in the night: %v", got)
	}
	if got := c.NotNow(at(22, 5)); len(got) != 0 {
		t.Errorf("the next morning: %v", got)
	}
	c.SetNotNow(logo, false, at(21, 23))
	if got := c.NotNow(at(21, 23)); !got[icon] || got[logo] {
		t.Errorf("taken up again: %v", got)
	}
	if got := nextMorning(at(22, 1)); !got.Equal(at(22, 4)) {
		t.Errorf("put back in the night: until %v", got)
	}
	// What it waits for happens: it is back.
	c.store.db.Exec(`INSERT INTO events (item, at, what, since, checked, happened, note) VALUES (?, 0, 'the release', ?, ?, ?, '')`,
		icon, at(21, 10).Unix(), at(21, 23).Unix(), at(21, 23).Unix())
	if got := c.NotNow(at(21, 23)); got[icon] {
		t.Error("still put back")
	}
	if c.SetNotNow("", true, at(21, 22)) == nil {
		t.Error("a task without an ID")
	}
}
