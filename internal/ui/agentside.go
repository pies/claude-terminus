package ui

import (
	"cmp"
	"os"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"claude-terminus/internal/claude"
)

// The agent sidebar, at the right of the panes: what one of a session's agents does, read from
// the transcript that Claude Code writes for it, again each second while it changes.

const agentWidth = 420

// newAgentSide makes the place for the agent sidebar, at the right of main.
func (w *Window) newAgentSide(main gtk.Widgetter) *gtk.Paned {
	w.agentSplit = gtk.NewPaned(gtk.OrientationHorizontal)
	w.agentBox = vbox(0, "agent-side")
	w.agentBox.SetVisible(false)
	w.agentBox.SetSizeRequest(260, -1)
	w.agentSplit.SetStartChild(main)
	w.agentSplit.SetEndChild(w.agentBox)
	w.agentSplit.SetResizeStartChild(true)
	w.agentSplit.SetResizeEndChild(false)
	w.agentSplit.SetShrinkStartChild(false)
	w.agentSplit.SetShrinkEndChild(false)
	return w.agentSplit
}

type agentView struct {
	*gtk.Box
	w      *Window
	c      *Conversation
	a      claude.Agent
	list   *gtk.ListBox
	scroll *gtk.ScrolledWindow
	status *gtk.Label
	path   string
	size   int64
	shown  bool
}

// showAgent opens an agent of a session in the sidebar.
func (w *Window) showAgent(c *Conversation, a claude.Agent) {
	if w.agent != nil {
		w.agent.shown = false
		w.agentBox.Remove(w.agent)
		takeApart(w.agent)
	}
	v := &agentView{Box: vbox(0), w: w, c: c, a: a, list: gtk.NewListBox(), scroll: gtk.NewScrolledWindow(),
		status: label("", "todo-quiet"), shown: true}
	head := hbox(8, "agent-head")
	head.Append(gtk.NewImageFromIconName("system-users-symbolic"))
	texts := vbox(0)
	texts.SetHExpand(true)
	title := label(cmp.Or(a.Text, "Agent"), "heading")
	title.SetEllipsize(pango.EllipsizeEnd)
	title.SetXAlign(0)
	title.SetTooltipText(a.Text)
	texts.Append(title)
	v.status.SetXAlign(0)
	v.status.SetEllipsize(pango.EllipsizeEnd)
	texts.Append(v.status)
	head.Append(texts)
	closeBtn := iconButton("window-close-symbolic", "Close", w.hideAgent)
	closeBtn.AddCSSClass("flat")
	closeBtn.SetVAlign(gtk.AlignCenter)
	head.Append(closeBtn)
	v.Append(head)
	v.list.SetSelectionMode(gtk.SelectionNone)
	v.list.AddCSSClass("conv-list")
	v.list.AddCSSClass("agent-list")
	spanSelect(v.list)
	v.scroll.SetChild(v.list)
	v.scroll.SetVExpand(true)
	v.scroll.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	v.Append(v.scroll)
	w.agent = v
	w.agentBox.Append(v)
	if !w.agentBox.Visible() {
		w.agentBox.SetVisible(true)
		idle(func() {
			if total := w.agentSplit.Width(); total > 0 {
				w.agentSplit.SetPosition(max(total/2, total-agentWidth))
			}
		})
	}
	v.read()
	after(1000, func() bool {
		if !v.shown {
			return false
		}
		v.read()
		return true
	})
}

func (w *Window) hideAgent() {
	if w.agent != nil {
		w.agent.shown = false
		w.agentBox.Remove(w.agent)
		takeApart(w.agent)
		w.agent = nil
	}
	w.agentBox.SetVisible(false)
	w.refocus()
}

// running is whether the agent still works.
func (v *agentView) running() bool {
	for _, a := range v.c.S.Agents {
		if v.a.ID != "" && a.ID == v.a.ID || v.a.ToolUseID != "" && a.ToolUseID == v.a.ToolUseID {
			return true
		}
	}
	return false
}

// read shows the agent's transcript again if it grew.
func (v *agentView) read() {
	kind := cmp.Or(v.a.Kind, "agent")
	state := kind + " · done"
	if v.running() {
		state = kind + " · working…"
	}
	if v.path == "" {
		v.path = claude.AgentTranscript(v.c.S.ID, v.a.ID, v.a.ToolUseID)
	}
	if v.path == "" {
		v.status.SetText(kind + " · its transcript is not written yet")
		return
	}
	v.status.SetText(state)
	st, err := os.Stat(v.path)
	if err != nil || st.Size() == v.size {
		return
	}
	v.size = st.Size()
	adj := v.scroll.VAdjustment()
	atEnd := adj.Value()+adj.PageSize() >= adj.Upper()-40
	for c := v.list.FirstChild(); c != nil; c = v.list.FirstChild() {
		v.list.Remove(c)
		takeApart(c)
	}
	cwd := v.c.S.Cwd
	h := claude.ReadAgent(v.path)
	for i, it := range h.Items {
		switch {
		case it.User != nil:
			if i == 0 { // what it was told: folded
				l := wrapped(it.User.Text, "todo-quiet")
				l.SetSelectable(true)
				l.SetMarginStart(12)
				e := fold("What it was told", l)
				e.SetMarginStart(12)
				e.SetMarginTop(8)
				v.list.Append(row(e, "agent-prompt"))
			} else {
				v.list.Append(userRow(it.User.Text, it.User.Images, cwd))
			}
		case it.Tool != nil:
			v.list.Append(newToolRow(it.Tool, cwd))
		case it.Text != "":
			v.list.Append(newTextRow(it.Text, cwd, it.Time))
		}
	}
	if atEnd {
		after(50, func() bool {
			adj.SetValue(adj.Upper() - adj.PageSize())
			return false
		})
	}
}

// agentsMenu lists a session's agents, and what else runs in the background, under the bar's
// "2 agents": an agent opens in the sidebar.
func (c *Conversation) agentsMenu(at gtk.Widgetter) {
	w := c.window()
	if w == nil {
		return
	}
	if len(c.S.Agents) == 0 {
		c.tasks("")
		return
	}
	pop, box := gtk.NewPopover(), vbox(0, "split-menu")
	item := func(icon, text, sub string, f func()) {
		line := hbox(8)
		line.Append(gtk.NewImageFromIconName(icon))
		l := label(text)
		l.SetEllipsize(pango.EllipsizeEnd)
		l.SetMaxWidthChars(50)
		l.SetXAlign(0)
		l.SetHExpand(true)
		line.Append(l)
		if sub != "" {
			line.Append(label(sub, "dim-label"))
		}
		b := gtk.NewButton()
		b.AddCSSClass("flat")
		b.SetChild(line)
		b.ConnectClicked(func() { pop.Popdown(); f() })
		box.Append(b)
	}
	for _, a := range c.S.Agents {
		item("system-users-symbolic", cmp.Or(a.Text, "Agent"), cmp.Or(a.Kind, "agent"), func() { w.showAgent(c, a) })
	}
	if len(c.S.Background) > 0 {
		box.Append(separator())
		item("utilities-terminal-symbolic", "Background tasks…", "", func() { c.tasks("") })
	}
	pop.SetChild(box)
	pop.SetParent(at)
	pop.ConnectClosed(func() { idle(pop.Unparent) })
	pop.Popup()
}

// window is the window that the conversation is in, or nil.
func (c *Conversation) window() *Window {
	if c.pane != nil {
		return c.pane.win
	}
	return c.home
}
