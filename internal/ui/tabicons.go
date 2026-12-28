package ui

import (
	"cmp"
	"log/slog"
	"slices"
	"time"

	"claude-terminus/internal/project"
	"claude-terminus/internal/server"
)

// Tab icons that Claude chooses (internal/server/icons.go), for tabs that asked for it (Choose
// Automatically in the icon dialog), or, with the preference, every tab without an icon. The server
// chooses and keeps them for its sessions; the app does it for those that run in the app.

// autoTabIcons: every tab without an icon gets one (Preferences).
var autoTabIcons = false

type tabIcons struct {
	asking  bool
	retryAt time.Time
}

// wantsIcon is whether Claude should choose a tab's icon now.
func wantsIcon(c *Conversation) bool {
	auto := c.autoIcon || c.icon == "" && !c.noIcon && autoTabIcons
	return auto && !c.closed && !c.serverIcons() && c.S.Title != "" && c.iconSession != c.S.ID
}

// checkIcons asks for the icons of the tabs that want one, unless it is asking already.
func (a *App) checkIcons() {
	for c := range a.conversations() {
		if autoTabIcons && c.serverIcons() && c.icon == "" && !c.noIcon && !c.autoIcon && !c.closed {
			c.autoIcon = true
			c.tellIcon()
		}
	}
	t := &a.icons
	if t.asking || time.Now().Before(t.retryAt) {
		return
	}
	var want []*Conversation
	var taken []string // also a tab's own, so that asking again gives another
	for c := range a.conversations() {
		if wantsIcon(c) && (c.computer == nil || c.Account == "") && (len(want) == 0 || c.Account == want[0].Account) && len(want) < server.IconsAtOnce {
			want = append(want, c)
		}
		if c.icon != "" && c.icon != project.Mascot && !slices.Contains(taken, c.icon) {
			taken = append(taken, c.icon)
		}
	}
	if len(want) == 0 {
		return
	}
	t.asking = true
	asked := make([]string, len(want)) // the conversation each was asked for
	var tabs []server.IconFor
	for i, c := range want {
		asked[i] = c.S.ID
		tabs = append(tabs, server.IconFor{Title: c.S.Title, Cwd: c.S.Cwd})
	}
	account := want[0].Account
	go func() {
		icons, err := server.AskIcons(account, tabs, taken)
		idle(func() {
			t.asking = false
			if err != nil {
				t.retryAt = time.Now().Add(server.IconRetry)
				return
			}
			for i, c := range want {
				// Not if the user chose one meanwhile, or cleared the conversation.
				if c.S.ID != asked[i] || !wantsIcon(c) {
					continue
				}
				c.iconSession = c.S.ID // also without a usable answer: not again and again
				if icon, ok := icons[i]; ok {
					c.icon, c.autoIcon = icon, true
					c.Changed()
				}
			}
			a.Save()
		})
	}()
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
