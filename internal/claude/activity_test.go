package claude

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestProposedHunks(t *testing.T) {
	raw := func(s string) json.RawMessage { return json.RawMessage(s) }
	got := ProposedHunks("Edit", raw(`{"old_string":"a\nb","new_string":"c"}`))
	if len(got) != 1 || !reflect.DeepEqual(got[0].Lines, []string{"-a", "-b", "+c"}) {
		t.Errorf("edit: %+v", got)
	}
	// A new file: only added lines.
	got = ProposedHunks("Write", raw(`{"content":"x\ny"}`))
	if len(got) != 1 || !reflect.DeepEqual(got[0].Lines, []string{"+x", "+y"}) {
		t.Errorf("write: %+v", got)
	}
	got = ProposedHunks("MultiEdit", raw(`{"edits":[{"old_string":"1","new_string":"2"},{"old_string":"3","new_string":"4"}]}`))
	if len(got) != 2 || got[1].Lines[0] != "-3" {
		t.Errorf("multi: %+v", got)
	}
	if ProposedHunks("Bash", raw(`{"command":"ls"}`)) != nil {
		t.Error("not an edit")
	}
}

func TestActivitySummaryAndDetail(t *testing.T) {
	cwd := "/work/shop"
	for _, c := range []struct {
		name  string
		input Args
		want  string
	}{
		{"Bash", Args{"command": "go test ./...", "description": "Run the tests\nall of them"}, "Run the tests"},
		{"Bash", Args{"command": "ls -la"}, "ls -la"},
		{"Read", Args{"file_path": "/work/shop/cart.py"}, "cart.py"},
		{"Grep", Args{"pattern": "total\\(", "path": "/elsewhere/x"}, "/elsewhere/x"}, // a path first
		{"WebSearch", Args{"query": "gtk4 drop target"}, "gtk4 drop target"},
		{"AskUserQuestion", Args{"questions": []any{map[string]any{"question": "Which one?\nmore"}}}, "Which one?"},
		{"Other", Args{"zeta": "z", "alpha": "a\nb", "n": 3.0}, "a"}, // the first key with text, always the same
	} {
		a := &Activity{Name: c.name, Input: c.input}
		if got := a.Summary(cwd); got != c.want {
			t.Errorf("%s %v: %q, want %q", c.name, c.input, got, c.want)
		}
	}
	if d := (&Activity{Name: "Bash", Input: Args{"command": "ls"}}).Detail(); d != "$ ls" {
		t.Error(d)
	}
	if d := (&Activity{Name: "Edit", Input: Args{"file_path": "x"}}).Detail(); d != "" {
		t.Error("an edit shows its diff instead:", d)
	}
	if d := (&Activity{Name: "Agent", Input: Args{"prompt": "look", "description": "d"}}).Detail(); d != "look" {
		t.Error(d)
	}
	if d := (&Activity{Name: "Other", Input: Args{"b": true, "a": "x", "n": 2.5, "list": []any{1}}}).Detail(); d != "a: x\nb: true\nn: 2.5" {
		t.Errorf("%q", d)
	}
}

func TestShortPaths(t *testing.T) {
	if got := Short("/work/shop/a/b.go", "/work/shop/"); got != "a/b.go" {
		t.Error(got)
	}
	if got := Short("/work/shopping/x", "/work/shop"); got != "/work/shopping/x" {
		t.Error("a folder named like it is not in it:", got)
	}
	if got := Short(Home+"/notes/x.md", "/work"); got != "~/notes/x.md" {
		t.Error(got)
	}
	if ShortPath(Home) != "~" || ShortPath("") != "?" || ShortPath("/etc/hosts") != "/etc/hosts" {
		t.Error("ShortPath")
	}
}

func TestSmallHelpers(t *testing.T) {
	if (&SessionInfo{Prompt: "fix it"}).DisplayTitle() != "fix it" || (&SessionInfo{Title: "T", Prompt: "p"}).DisplayTitle() != "T" ||
		(&SessionInfo{}).DisplayTitle() != "(untitled)" {
		t.Error("DisplayTitle")
	}
	now := time.Now()
	for d, want := range map[time.Duration]string{0: "just now", 5 * time.Minute: "5 min ago", 3 * time.Hour: "3 h ago", 50 * time.Hour: "2 d ago"} {
		if got := Ago(now.Add(-d)); got != want {
			t.Errorf("Ago %v: %q", d, got)
		}
	}
	for d, want := range map[time.Duration]string{0: "now", 5 * time.Minute: "5m", 3 * time.Hour: "3h", 50 * time.Hour: "2d"} {
		if got := ShortAgo(now.Add(-d)); got != want {
			t.Errorf("ShortAgo %v: %q", d, got)
		}
	}
	if old := now.AddDate(0, -2, 0); ShortAgo(old) != old.Format("Jan 2") {
		t.Error("an old one: its day")
	}
	for name, ok := range map[string]bool{"Work": true, "": false, "a/b": false, ".hidden": false} {
		if ValidAccount(name) != ok {
			t.Errorf("ValidAccount(%q)", name)
		}
	}
	if PastePlaceholder(2, 30) != "[Pasted text #2 +30 lines]" || PastePlaceholder(1, 0) != "[Pasted text #1]" {
		t.Error("PastePlaceholder")
	}
	for id, want := range map[string]string{"claude-opus-5-5": "Opus 5.5", "sonnet-4-6[1m]": "Sonnet 4.6", "claude-fable-5-2-20270101": "Fable 5.2", "claude-x": "x", "": ""} {
		if got := ModelName(id); got != want {
			t.Errorf("ModelName(%q) = %q", id, got)
		}
	}
	if !equalJSON(map[string]any{"a": 1, "b": []int{2}}, map[string]any{"b": []int{2}, "a": 1}) || equalJSON(1, "1") {
		t.Error("equalJSON")
	}
	if !strings.HasPrefix(AccountLabel(""), "Main") {
		t.Error(AccountLabel(""))
	}
}

func TestAskAnswer(t *testing.T) {
	if got, err := askAnswer([]byte(`warning first {"result":"🦊","is_error":false}`), nil); err != nil || got != "🦊" {
		t.Errorf("%q %v", got, err)
	}
	if _, err := askAnswer([]byte(`{"result":"Usage limit reached","is_error":true}`), nil); err == nil || !strings.Contains(err.Error(), "Claude: Usage limit") {
		t.Errorf("%v", err)
	}
	if _, err := askAnswer(nil, nil); err == nil || err.Error() != "claude gave no answer" {
		t.Errorf("%v", err)
	}
	if _, err := askAnswer([]byte("command not found"), nil); err == nil || err.Error() != "command not found" {
		t.Errorf("%v", err)
	}
}
