package server

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"terminus/internal/todo"
)

func TestListPage(t *testing.T) {
	withListFile(t, "- Shop\n  - Fix totals ^aaaa\n  - Call the bank ^bbbb\n")
	_, path, s := onNetwork(t)
	s.startLists()
	t.Cleanup(s.lists.close)
	c := local(t, path)
	ask(t, c, Call{Do: "network", Text: "on"})
	r, err := Pair(newLink(t, c), "phone")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var page *todo.Page
	phone, err := r.Connect(func(u *Update, _ *Overview) {
		if u != nil && u.Page != nil {
			mu.Lock()
			page = u.Page.Page
			mu.Unlock()
		}
	}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(phone.Close)
	has := func(id string) bool {
		mu.Lock()
		defer mu.Unlock()
		if page == nil {
			return false
		}
		_, ok := page.Tasks[id]
		return ok
	}
	id := ask(t, phone, Call{Do: "lists"}).Lists[0].ID
	ask(t, phone, Call{Do: "list-page", Key: id})
	eventually(t, "the page comes", func() bool { return has("aaaa") && has("bbbb") })
	ask(t, phone, Call{Do: "list-do", Key: id, Action: &todo.Action{Do: "Tick", Args: []json.RawMessage{[]byte(`"aaaa"`), []byte("true")}}})
	if has("aaaa") {
		t.Error("what came of it was not there with the answer")
	}
	w := ask(t, phone, Call{Do: "list-work", Key: id, Request: "bbbb", Text: "today"}).Work
	if w == nil || !strings.Contains(w.Text, "Call the bank") || !strings.HasSuffix(w.Text, "today") || w.Cwd == "" || w.Session != "" {
		t.Errorf("%+v", w)
	}
	if _, err := phone.Call(Call{Do: "list-work", Key: id, Request: "gone"}); err == nil {
		t.Error("work on a task that isn't there")
	}
}
