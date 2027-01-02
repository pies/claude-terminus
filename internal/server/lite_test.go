package server

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"terminus/internal/claude"
)

// TestLightRows: a phone gets the steps as it shows them, and all of one when it is opened.
func TestLightRows(t *testing.T) {
	_, path := setUp(t)
	const id = "0d3c1c52-3a4e-4f7a-9c55-0123456789ac"
	picture, long := strings.Repeat("QUJD", 50_000), strings.Repeat("żółw ", 400)
	var b strings.Builder
	for i := range 300 {
		fmt.Fprintf(&b, `{"type":"user","cwd":"/tmp","message":{"role":"user","content":"p%d"}}`+"\n", i)
		fmt.Fprintf(&b, `{"type":"assistant","cwd":"/tmp","message":{"role":"assistant","id":"m%d","content":[{"type":"tool_use","id":"t%d","name":"Bash","input":{"command":%q,"description":"Look"}}]}}`+"\n", i, i, long)
		fmt.Fprintf(&b, `{"type":"user","cwd":"/tmp","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t%d","content":[{"type":"text","text":%q},{"type":"image","source":{"type":"base64","media_type":"image/png","data":%q}}]}]}}`+"\n", i, long, picture)
	}
	dir := filepath.Join(claude.ProjectsDir, "-tmp")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, id+".jsonl"), []byte(b.String()), 0o600)
	k := &device{}
	k.connect(t, path)
	defer k.Close()
	o, err := k.Call(Call{Do: "open", Open: &Open{ID: id, Resume: true, Setup: Setup{Cwd: "/tmp"}}})
	if err != nil {
		t.Fatal(err)
	}
	h := lastServer.find(o.Key)
	all, _, _ := h.since(0, 0, false)
	data, _, _ := h.since(0, 0, true)
	var u Update
	if err := json.Unmarshal(data, &u); err != nil {
		t.Fatal(err)
	}
	if len(data) > len(all)/50 {
		t.Errorf("%d bytes of %d", len(data), len(all))
	}
	whole := func(c Call, r *Row) {
		t.Helper()
		if r.Cut == nil || r.Cut.Images != 1 || len(r.Tool.Images) > 0 || !strings.HasSuffix(r.Tool.Text, "…") || strings.Contains(r.Tool.Text, "\uFFFD") || r.Tool.Input["description"] != "Look" {
			t.Fatalf("%+v %+v", r.Cut, r.Tool)
		}
		c.Do, c.Key = "row", o.Key
		p, err := k.Call(c)
		if err != nil || len(p.Past.Rows) != 1 {
			t.Fatal(p, err)
		}
		if w := p.Past.Rows[0]; w.Cut != nil || w.Tool.ID != r.Tool.ID || w.Tool.Images[0] != picture || !strings.HasPrefix(w.Tool.Text, long) || w.Tool.Input["command"] != long {
			t.Errorf("%+v", w.Tool.ID)
		}
	}
	last := u.Rows[len(u.Rows)-1]
	whole(Call{Epoch: u.Epoch, Row: last.N}, last)
	if _, err := k.Call(Call{Do: "row", Key: o.Key, Epoch: u.Epoch + 1, Row: last.N}); err == nil {
		t.Error("a row of another conversation")
	}
	past := u.Rows[0].Note.Past
	p, err := k.Call(Call{Do: "history", Key: o.Key, Past: past, Light: true})
	if err != nil {
		t.Fatal(err)
	}
	for i, r := range p.Past.Rows {
		if r.Tool != nil {
			whole(Call{Past: past, Row: i}, r)
			break
		}
	}
	// The session itself has lost nothing.
	if again, _, _ := h.since(0, 0, false); len(again) != len(all) {
		t.Error("its rows were cut")
	}
}
