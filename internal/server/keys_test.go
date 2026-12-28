package server

import (
	"testing"
	"time"
)

// A change on one computer reaches all the others, from either end.
func TestKeysEverywhere(t *testing.T) {
	attic, desk, laptop := stationAt(t), stationAt(t), stationAt(t)
	atticLink := attic.link(t)
	ask(t, desk.enter(t), Call{Do: "add-computer", Text: atticLink, Work: true})
	deskLink := desk.link(t)
	ask(t, laptop.enter(t), Call{Do: "add-computer", Text: deskLink, Work: true})

	change := func(at *station, key string) {
		k := at.enter(t)
		kept, err := ChangeKeys(map[string][]string{"win.todo": {key}})
		if err != nil {
			t.Fatal(err)
		}
		ask(t, k, Call{Do: "keys", Keys: &kept})
	}
	has := func(at *station, key string) bool {
		own := at.others.keys.read().Own["win.todo"]
		return len(own) == 1 && own[0] == key
	}
	change(laptop, "<Control>1")
	eventually(t, "the laptop's keys go up", func() bool { return has(desk, "<Control>1") && has(attic, "<Control>1") })
	change(desk, "<Control>2")
	eventually(t, "the desk's go to the attic", func() bool { return has(attic, "<Control>2") })
	k := laptop.enter(t) // asks from time to time
	eventually(t, "and the laptop fetches them", func() bool {
		laptop.others.mu.Lock()
		laptop.others.asked = time.Time{}
		laptop.others.mu.Unlock()
		ask(t, k, Call{Do: "computers"})
		return has(laptop, "<Control>2")
	})

	old := Keys{Own: map[string][]string{}, Changed: time.Now().Add(-time.Hour)}
	if r := ask(t, k, Call{Do: "keys", Keys: &old}); len(r.Keys.Own) != 1 {
		t.Errorf("older keys won: %+v", r.Keys)
	}
	ahead := Keys{Own: map[string][]string{}, Changed: time.Now().Add(time.Hour)} // a wrong clock
	ask(t, k, Call{Do: "keys", Keys: &ahead})
	change(laptop, "<Control>3")
	if !has(laptop, "<Control>3") {
		t.Error("a clock that is ahead keeps the user's change out")
	}
	if _, err := k.Call(Call{Do: "keys", Keys: &Keys{Own: map[string][]string{"a": make([]string, 11)}, Changed: time.Now().Add(9 * time.Hour)}}); err == nil {
		t.Error("nonsense was kept")
	}
	eventually(t, "the last change is everywhere", func() bool { return has(attic, "<Control>3") }) // it is still written
}
