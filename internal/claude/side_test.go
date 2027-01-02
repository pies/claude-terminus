package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestSideInHistory(t *testing.T) {
	side := &Side{Question: "Why </side-session>?", Answer: "As it says:\n\"so\""}
	if got, rest := splitSide(side.Note() + "Go on"); got == nil || *got != *side || rest != "Go on" {
		t.Errorf("%+v, %q", got, rest)
	}
	if got, rest := splitSide("<side-session>half"); got != nil || rest != "<side-session>half" {
		t.Errorf("%+v, %q", got, rest)
	}
	ProjectsDir = t.TempDir()
	path := filepath.Join(ProjectsDir, "-w", "side.jsonl")
	os.MkdirAll(filepath.Dir(path), 0o755)
	var data []byte
	for _, text := range []string{"Build it", (&Side{}).Note() + "What is this?"} {
		line, _ := json.Marshal(map[string]any{"type": "user", "uuid": text[:5], "message": map[string]any{"role": "user", "content": text}})
		data = append(append(data, line...), '\n')
	}
	os.WriteFile(path, data, 0o600)
	h := ReadHistory("side", "")
	if len(h.Items) != 2 || h.Items[0].User.Side != nil || h.Items[1].User.Side == nil || h.Items[1].User.Text != "What is this?" {
		t.Errorf("%+v", h.Items)
	}
}
