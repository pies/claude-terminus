package ui

import (
	"cmp"
	"log/slog"

	"claude-terminus/internal/server"
)

// Tab icons that Claude chooses (internal/server/icons.go), for tabs that asked for it (Choose
// Automatically in the icon dialog), or, with the preference, every tab without an icon. The servers
// choose and keep them.

// autoTabIcons: every tab without an icon gets one (Preferences).
var autoTabIcons = false

// checkIcons asks for the icons of the tabs that want one.
func (a *App) checkIcons() {
	for c := range a.conversations() {
		if autoTabIcons && c.serverIcons() && c.icon == "" && !c.noIcon && !c.autoIcon && !c.closed {
			c.autoIcon = true
			c.tellIcon()
		}
	}
}

// serverIcons is whether the server of the session chooses and keeps its icon: not one from before
// that. Before the first connection, it is taken to.
func (c *Conversation) serverIcons() bool {
	if c.far == nil {
		return false
	}
	l := c.far.link
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.client == nil || l.client.Icons
}

// iconNow is what the tab has, for the server. nil: nothing was chosen.
func (c *Conversation) iconNow() *server.Icon {
	i := server.Icon{Icon: c.icon, Auto: c.autoIcon || autoTabIcons && c.icon == "" && !c.noIcon, None: c.noIcon, For: c.iconSession}
	if i == (server.Icon{}) {
		return nil
	}
	return &i
}

// tellIcon is for after a change here.
func (c *Conversation) tellIcon() {
	if c.serverIcons() {
		c.far.try(server.Call{Do: "icon", Icon: cmp.Or(c.iconNow(), &server.Icon{})}, func(_ *server.Reply, err error) {
			if err != nil {
				slog.Warn("the icon was not kept", "error", err)
			}
		})
	}
}

// takeIcon is the session's, from the server.
func (c *Conversation) takeIcon(i *server.Icon) {
	if i == nil || i.Icon == c.icon && i.Auto == c.autoIcon && i.None == c.noIcon && i.For == c.iconSession {
		return
	}
	c.icon, c.autoIcon, c.noIcon, c.iconSession = i.Icon, i.Auto, i.None, i.For
	c.Changed()
}
