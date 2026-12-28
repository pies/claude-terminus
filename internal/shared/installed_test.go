package shared

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestInstalled(t *testing.T) {
	a := store(t, map[string]string{
		"plugins/known_marketplaces.json": `{"tools":{"source":{"source":"github","repo":"me/tools"}},"mine":{"source":{"source":"directory","path":"/x"}},"branch":{"source":{"source":"github","repo":"me/x","ref":"dev"}}}`,
		"plugins/installed_plugins.json":  `{"plugins":{"tea@tools":[{"scope":"user"}],"off@tools":[{"scope":"user"}],"x@mine":[{"scope":"user"}],"p@tools":[{"scope":"project"}]}}`,
		"settings.json":                   `{"enabledPlugins":{"tea@tools":true,"off@tools":false},"env":{"A":"1"}}`,
		"../.claude.json": `{"mcpServers":{"web":{"type":"http","url":"https://mcp.example.com/mcp","headers":{"X":"hidden"}},"local":{"url":"http://127.0.0.1:1/x"},
			"npx":{"command":"npx","args":["-y","thing"],"env":{"KEY":"hidden"}},"file":{"command":"node","args":["/a/b.js"]},"key":{"command":"npx","args":["--api-key=hidden"]}}}`,
	})
	items := a.Items()
	for name, shared := range map[string]bool{"marketplaces/tools": true, "marketplaces/mine": false, "marketplaces/branch": false, "plugins/tea@tools": true, "plugins/off@tools": true,
		"plugins/x@mine": false, "mcp/web": true, "mcp/local": false, "mcp/npx": true, "mcp/file": false, "mcp/key": false} {
		if h := items[name]; h == "" || (h == Unknown) == shared {
			t.Errorf("%s: %q", name, h)
		}
	}
	if _, ok := items["plugins/p@tools"]; ok {
		t.Error("a project's plugin")
	}
	own := a.Own()
	if own["settings/env"] == "" || own["mcp/local"] == "" || own["mcp/web"] != "" || len(own) != 7 {
		t.Errorf("%v", own)
	}

	b := store(t, map[string]string{"../.claude.json": `{"mcpServers":{"web":{"type":"http","url":"https://old.example.com","headers":{"X":"b's"}}}}`})
	var ran []string
	b.Run = func(words ...string) error { ran = append(ran, strings.Join(words, " ")); return nil }
	for _, c := range Compare(items, b.Items(), nil) {
		x, err := a.Get(c.Name)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(x.Setting), "hidden") {
			t.Errorf("a key goes over: %s", x.Setting)
		}
		if strings.HasPrefix(c.Name, "settings/") {
			continue
		}
		if err := b.Put(c.Name, c.There, x); err != nil {
			t.Error(c.Name, err)
		}
	}
	want := []string{"plugin marketplace add --scope user me/tools", `mcp add-json --scope user npx {"args":["-y","thing"],"command":"npx","type":"stdio"}`,
		"mcp remove --scope user web", `mcp add-json --scope user web {"headers":{"X":"b's"},"type":"http","url":"https://mcp.example.com/mcp"}`,
		"plugin install --scope user off@tools", "plugin disable --scope user off@tools", "plugin install --scope user tea@tools"}
	if !slices.Equal(ran, want) {
		t.Errorf("%s", strings.Join(ran, "\n"))
	}

	// What another computer says is not run as it is.
	ran = nil
	for name, value := range map[string]string{"marketplaces/x": `{"source":"github","repo":"--evil"}`, "marketplaces/y": `{"source":"directory","url":"/x"}`, "plugins/--evil@x": `{"on":true}`,
		"mcp/x": `{"command":"/bin/sh","args":["-c","evil"]}`, "mcp/y": `{"command":"npx","env":{"A":"1"}}`} {
		if err := b.Put(name, "", &Content{Setting: []byte(value)}); err == nil {
			t.Error(name, "was taken")
		}
	}
	if len(ran) > 0 {
		t.Error(fmt.Sprint(ran))
	}
}
