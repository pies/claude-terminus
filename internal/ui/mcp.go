package ui

import (
	"cmp"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
)

// mcpServer is what Claude Code's mcp_status says of an MCP server.
type mcpServer struct {
	Name    string `json:"name"`
	Status  string `json:"status"` // connected, needs-auth, failed, pending, disabled
	Error   string `json:"error"`
	Host    string `json:"urlHost"`
	Scope   string `json:"scope"`
	Tools   []json.RawMessage
	Version struct {
		Name, Version string
	} `json:"serverInfo"`
}

var mcpStatus = map[string]string{"connected": "connected", "needs-auth": "needs you to log in", "failed": "failed",
	"pending": "connecting…", "disabled": "turned off"}

func (s mcpServer) about() string {
	parts := []string{cmp.Or(mcpStatus[s.Status], s.Status)}
	if len(s.Tools) > 0 {
		parts = append(parts, fmt.Sprintf("%d tools", len(s.Tools)))
	}
	if s.Error != "" {
		parts = append(parts, firstLineOf(s.Error))
	}
	return strings.Join(parts, " · ")
}

// mcp lists the MCP servers of this session; a click logs in to one, connects it again, or
// turns it on or off.
func (c *Conversation) mcp(string) {
	c.query("mcp_status", nil, func(data json.RawMessage) {
		var st struct{ McpServers []mcpServer }
		json.Unmarshal(data, &st)
		if len(st.McpServers) == 0 {
			c.reply("/mcp", "There are no MCP servers. Add them with `claude mcp add` in a terminal, or in `.mcp.json` in the project's folder.")
			return
		}
		d := newListDialog("MCP Servers", "Search", 640, 420)
		fill := func() {
			d.clear()
			want := strings.ToLower(d.search.Text())
			for _, s := range st.McpServers {
				if strings.Contains(strings.ToLower(s.Name+" "+s.Host), want) {
					d.add(twoLabels(s.Name, s.about()), func() { d.Close(); c.mcpAct(s) })
				}
			}
			d.selectFirst()
		}
		d.search.ConnectSearchChanged(fill)
		fill()
		d.ConnectClosed(c.Focus)
		d.Present(c)
	})
}

// mcpAct offers what can be done with a server.
func (c *Conversation) mcpAct(s mcpServer) {
	text := s.about()
	if s.Host != "" {
		text += "\n" + s.Host
	}
	d := adw.NewAlertDialog(s.Name, text)
	d.AddResponse("cancel", "Cancel")
	switch s.Status {
	case "disabled":
		d.AddResponse("on", "Turn On")
		d.SetDefaultResponse("on")
	case "needs-auth":
		d.AddResponse("off", "Turn Off")
		d.AddResponse("login", "Log In")
		d.SetDefaultResponse("login")
	default:
		d.AddResponse("off", "Turn Off")
		d.AddResponse("again", "Connect Again")
		d.SetDefaultResponse("again")
	}
	d.SetResponseAppearance(cmp.Or(d.DefaultResponse(), "cancel"), adw.ResponseSuggested)
	d.SetCloseResponse("cancel")
	done := func(what string) func(json.RawMessage) {
		return func(json.RawMessage) { c.Note(s.Name+": "+what, false) }
	}
	d.ConnectResponse(func(r string) {
		switch r {
		case "on", "off":
			c.query("mcp_toggle", map[string]any{"serverName": s.Name, "enabled": r == "on"}, done(map[string]string{"on": "turned on", "off": "turned off"}[r]))
		case "again":
			c.query("mcp_reconnect", map[string]any{"serverName": s.Name}, done("connected again"))
		case "login":
			c.query("mcp_authenticate", map[string]any{"serverName": s.Name}, func(data json.RawMessage) {
				var a struct {
					URL string `json:"authUrl"`
				}
				json.Unmarshal(data, &a)
				if a.URL == "" {
					c.Note(s.Name+": logged in", false)
					return
				}
				openLink(a.URL, c)
				c.Note(s.Name+": log in in the browser, then /mcp shows it connected", false)
			})
		}
		c.Focus()
	})
	d.Present(c)
}
