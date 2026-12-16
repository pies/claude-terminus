package ui

import (
	"encoding/json"
	"testing"
)

// The closed tabs are kept in the state file: the tab's own fields and its place.
func TestClosedTabJSON(t *testing.T) {
	in := []closedTab{{tabState{ID: "s1", Cwd: "/w", Title: "T", At: "u7"}, 2}}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out []closedTab
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || out[0].ID != "s1" || out[0].Title != "T" || out[0].At != "u7" || out[0].Pos != 2 {
		t.Errorf("%s → %+v", b, out)
	}
}
