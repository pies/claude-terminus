package ui

import (
	"strings"
	"testing"

	"claude-terminus/internal/todo"
)

const areas = `- Podcasts ^aaaa
  - In the car: ^bbbb
    - Judge the picks ^cccc
    - Fix the queue ^dddd
      - Find the cause ^eeee
      - Fix it ^ffff
  - Web version ^gggg

- Shop ^hhhh
  - Answer Ann ^iiii
  - Release 1.2 ^jjjj
  - Pay the bill ^kkkk
`

func TestNextSections(t *testing.T) {
	kinds := map[string]string{"cccc": todo.Judge, "gggg": todo.Later, "iiii": todo.Reply, "dddd": todo.Test}
	prio := map[string]int{"kkkk": 1}
	got := nextSections(todo.Parse(areas), kinds, prio, nil, func(id string) (bool, bool) { return id == "jjjj", false })
	var said []string
	for _, s := range got {
		line := s.name + ":"
		for _, x := range s.tasks {
			line += " " + x.it.ID + "(" + x.place + ")"
		}
		said = append(said, line)
	}
	want := "First: kkkk(Shop) iiii(Shop)|To judge: cccc(Podcasts: In the car)|To test: dddd(Podcasts: In the car)|Waiting: jjjj(Shop)|Later: gggg(Podcasts)"
	if s := strings.Join(said, "|"); s != want {
		t.Errorf("\n%s\n%s", s, want)
	}
	// What a task waited for happened: it is on top, whatever its kind.
	got = nextSections(todo.Parse(areas), map[string]string{"jjjj": todo.Waiting}, nil, map[string]bool{"jjjj": false}, func(id string) (bool, bool) { return false, id == "jjjj" })
	if got[0].name != "First" || got[0].tasks[0].it.ID != "jjjj" {
		t.Errorf("%+v", got[0])
	}
	// Put back: apart, whatever its priority; an idea stays one.
	got = nextSections(todo.Parse(areas), kinds, prio, map[string]bool{"kkkk": true, "gggg": true}, func(string) (bool, bool) { return false, false })
	if n := len(got); got[n-2].name != "Not now" || len(got[n-2].tasks) != 1 || got[n-2].tasks[0].it.ID != "kkkk" || got[n-1].tasks[0].it.ID != "gggg" {
		t.Errorf("%+v", got)
	}
}

func TestGroupsInList(t *testing.T) {
	items := todo.Parse(areas)
	if n := laterCount(items, map[string]string{"gggg": todo.Later, "aaaa": todo.Later}); n != 1 {
		t.Errorf("later: %d", n)
	}
	if _, ok := subCounts(items)["bbbb"]; ok {
		t.Error("a group isn't a task with steps")
	}
	// Tasks of a group are sorted; the steps of a task keep their order.
	score := map[string]float64{"dddd": 5, "cccc": 1, "ffff": 9, "eeee": 1}
	group := rank(items, func(it *todo.Item) float64 { return score[it.ID] }, false)[0].Children[0]
	if group.Children[0].ID != "dddd" || group.Children[0].Children[0].ID != "eeee" {
		t.Errorf("%s first, its steps from %s", group.Children[0].ID, group.Children[0].Children[0].ID)
	}
	// A group with nothing open goes with its done tasks.
	done := todo.Parse("- Shop\n  - Fixes:\n    + one\n  - two\n")
	if left := openOnly(done); len(left[0].Children) != 1 || left[0].Children[0].Text != "two" {
		t.Errorf("%+v", left[0].Children)
	}
}

func TestGroupsLast(t *testing.T) {
	got := groupsLast(todo.Parse(areas)[0].Children)
	if got[0].ID != "gggg" || got[1].ID != "bbbb" {
		t.Errorf("%s %s", got[0].ID, got[1].ID)
	}
}

func TestDropText(t *testing.T) {
	if dropText(map[string]bool{"a": false}) != "Drop All" || dropText(map[string]bool{"a": false, "b": true}) != "Drop the Others" {
		t.Error("wrong button")
	}
}
