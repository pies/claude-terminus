package ui

import (
	"encoding/json"
	"strings"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"terminus/internal/claude"
	"terminus/internal/project"
)

// A side session is a copy of a session (the main one), for a talk about something while that one
// works on. /btw opens it, next to the main one and in one group with it. What the two share is
// folded; what comes of the talk goes back with Send to Main.

// openSide opens one, which goes on from a quick question and its answer if there is one.
func (c *Conversation) openSide(question, answer string) {
	if c.closed || c.pane == nil {
		return
	}
	has := c.Resumable() || c.onlyCopy() || c.computer != nil && len(c.prompts) > 0
	if !has && question == "" {
		c.hint("There is no conversation yet", 2000)
		return
	}
	title := "Side session"
	if question != "" {
		title = firstWords(question)
	}
	n := c.goOn("", title)
	if !has {
		n.fork = ""
	}
	n.side = &project.Side{Of: c.tabKey, Session: c.S.ID, Question: question, Answer: answer}
	c.putChild(n)
	n.sideBar.update()
	if !has {
		n.showSide()
	}
}

// putChild opens another session in one group with this one, after the group's other tabs.
func (c *Conversation) putChild(n *Conversation) {
	p := c.pane
	g := c.inGroup()
	if g == nil {
		g = p.win.newGroup()
		c.setGroup(g)
	}
	n.setGroup(g)
	page := p.put(n, p.lastOf(g)+1)
	p.win.activate(p)
	p.view.SetSelectedPage(page)
	p.win.app.regroup()
}

// offerSide is the button under a quick answer.
func (c *Conversation) offerSide(question, answer string) {
	b := gtk.NewButtonWithLabel("Continue in a Tab")
	b.SetCSSClasses([]string{"pill", "conv-earlier"})
	b.SetHAlign(gtk.AlignStart)
	b.SetMarginStart(20)
	b.SetFocusOnClick(false)
	b.SetTooltipText("Opens a copy of this session that goes on from here")
	b.ConnectClicked(func() { c.openSide(question, answer) })
	c.add(row(b))
}

// sideNote is what goes with a prompt: the first one of a side session says what that is.
func (c *Conversation) sideNote(text string) *claude.Side {
	s := c.side
	if s == nil || s.Told || strings.HasPrefix(text, "/") { // (a command has to come first in its message)
		return nil
	}
	s.Told = true
	about := s.Question
	if about == "" {
		about = text
	}
	if c.S.Title == "Side session" && strings.TrimSpace(about) != "" {
		c.S.Rename(firstWords(about))
	}
	theApp.Save()
	return &claude.Side{Question: s.Question, Answer: s.Answer}
}

// showSide shows, in one that has no message of its own yet, where it starts.
func (c *Conversation) showSide() {
	if c.side != nil && !c.side.Told && len(c.sideRows) == 0 {
		c.startsHere(&claude.Side{Question: c.side.Question, Answer: c.side.Answer})
	}
}

// startsHere marks where the side session starts, with the question and answer it goes on from.
func (c *Conversation) startsHere(s *claude.Side) {
	for _, r := range c.sideRows { // shown before its first message was there; or a side session's side session
		c.list.Remove(r)
	}
	c.sideRows, c.sideMark, c.sideHide = nil, nil, nil
	if c.side != nil {
		line := hbox(8)
		line.SetHAlign(gtk.AlignCenter)
		line.Append(label("Side session", "dim-label", "caption"))
		c.sideHide = gtk.NewButtonWithLabel("Hide the Main Session")
		c.sideHide.SetCSSClasses([]string{"pill", "conv-earlier"})
		c.sideHide.SetTooltipText("Hides what came before: it is the main session's")
		c.sideHide.SetFocusOnClick(false)
		c.sideHide.SetVisible(false)
		c.sideHide.ConnectClicked(func() {
			c.foldShared()
			c.stick, c.fromEnd = false, 0
			after(50, func() bool { c.scroll.VAdjustment().SetValue(0); return false }) // where it starts
		})
		line.Append(c.sideHide)
		c.sideMark = row(line, "conv-side-start")
		c.add(c.sideMark)
		c.sideRows = append(c.sideRows, c.sideMark)
	}
	if s.Question == "" {
		return
	}
	q := userRow("/btw "+s.Question, nil, c.filesFrom())
	a := newTextRow(s.Answer, c.filesFrom(), "")
	c.add(q)
	c.add(a)
	if !c.loading || c.side != nil && !c.side.Told {
		c.sideRows = append(c.sideRows, q, a.ListBoxRow)
	}
}

// foldShared hides what the side session shares with its main one.
func (c *Conversation) foldShared() {
	if c.sideMark != nil && c.sideMark.Index() > c.from {
		c.hideBefore(c.sideMark.Index())
	}
}

// atShared is whether just the shared part is hidden: scrolling up doesn't bring it back.
func (c *Conversation) atShared() bool {
	return c.sideMark != nil && c.from > 1 && c.sideMark.Index() == c.from
}

// mainOne is the tab of a side session's main one, which opens again if it was closed.
func (c *Conversation) mainOne() *Conversation {
	s := c.side
	if s == nil || c.pane == nil {
		return nil
	}
	for o := range theApp.conversations() {
		if o.tabKey == s.Of && !o.closed {
			return o
		}
	}
	if o := theApp.session(s.Session); o != nil {
		return o
	}
	if c.computer == nil && claude.FindTranscript(s.Session) == "" {
		c.hint("Its main session is gone", 3000)
		return nil
	}
	st := tabState{Key: s.Of, ID: s.Session, Cwd: c.S.Cwd, Account: c.Account, Group: c.groupID()}
	if c.computer != nil {
		st.Computer = c.computer.id()
	}
	page := c.pane.restoreAt(st, c.pane.view.PagePosition(c.pane.view.Page(c)))
	return theApp.conversation(page)
}

const forMain = "The user wants to tell the main session what came of this side conversation. Write that message: what was found out or decided here, " +
	"and the facts, files and reasons the main session needs for it. It knows everything from before the side conversation, and nothing from it. " +
	"Be short. Write only the message itself, in the language of the conversation."

// sendToMain sums the side session up, in the prompt of its main one: the user sends it.
func (c *Conversation) sendToMain() {
	switch {
	case c.side == nil || c.summing:
		return
	case !c.side.Told && c.side.Question == "":
		c.hint("Nothing was said here yet", 2000)
		return
	case !c.side.Told: // only the quick question
		c.giveMain("I asked on the side: " + c.side.Question + "\n\nThe answer was:\n" + c.side.Answer)
		return
	case c.S.Out == nil:
		c.hint("The session is not running", 2000)
		return
	}
	c.summing = true
	c.sideBar.update()
	c.S.Query("side_question", map[string]any{"question": forMain}, func(data json.RawMessage, err error) {
		if c.closed {
			return
		}
		c.summing = false
		c.sideBar.update()
		var a struct{ Response string }
		json.Unmarshal(data, &a)
		switch {
		case err != nil:
			c.Note("No summary: "+err.Error(), true)
		case strings.TrimSpace(a.Response) == "":
			c.Note("Claude wrote no summary", true)
		default:
			c.giveMain("From a side session, “" + c.Label() + "”:\n\n" + strings.TrimSpace(a.Response))
		}
	})
}

func (c *Conversation) giveMain(text string) {
	m := c.mainOne()
	if m == nil {
		return
	}
	if had := strings.TrimSpace(m.unsent()); had != "" {
		text = had + "\n\n" + text
	}
	m.setPrompt(text, true)
	theApp.focus(m)
	m.hint("From the side session: press Enter to send it", 5000)
}

// sideBar is at the top of a side session, and of a child with its own worktree (child.go).
type sideBar struct {
	*gtk.Box
	c    *Conversation
	text *gtk.Label
	send *gtk.Button
	ask  *gtk.Button
}

func newSideBar(c *Conversation) *sideBar {
	b := &sideBar{Box: hbox(8, "task-bar"), c: c, text: label("")}
	b.text.SetEllipsize(pango.EllipsizeEnd)
	b.text.SetHExpand(true)
	b.Append(b.text)
	button := func(text, tip string, f func()) *gtk.Button {
		w := gtk.NewButtonWithLabel(text)
		w.AddCSSClass("flat")
		w.SetFocusOnClick(false)
		w.SetTooltipText(tip)
		w.ConnectClicked(f)
		b.Append(w)
		return w
	}
	button("Go to Main", "Shows the main session", func() {
		if c.side == nil {
			if m := c.parent(); m != nil {
				theApp.focus(m)
			} else {
				c.hint("Its main session is not open", 3000)
			}
			return
		}
		if m := c.mainOne(); m != nil {
			theApp.focus(m)
		}
	})
	b.send = button("Send to Main", "Puts a summary of this side session in the main one's prompt, for you to send", c.sendToMain)
	b.ask = button("Ask to Merge", "Has the main session merge this branch, as soon as it is free", c.askMerge)
	b.SetVisible(false)
	return b
}

func (b *sideBar) update() {
	c := b.c
	child := c.tree != nil && c.ownTree()
	b.SetVisible(c.side != nil || child)
	b.send.SetVisible(c.side != nil)
	b.ask.SetVisible(child)
	if child && theApp != nil {
		text := "Child session · "
		if m := c.parent(); m != nil {
			text = "Child of “" + m.Label() + "” · "
		}
		b.text.SetText(text + treeText(c.tree))
		b.text.SetTooltipText(c.tree.Root)
		b.ask.SetSensitive(!c.tree.Asked && (c.tree.Dirty || c.tree.Ahead > 0))
	}
	if c.side == nil || theApp == nil {
		return
	}
	text := "Side session"
	for o := range theApp.conversations() {
		if o.tabKey == c.side.Of {
			text = "Side session of “" + o.Label() + "”"
		}
	}
	b.text.SetText(text)
	b.send.SetSensitive(!c.summing)
	if c.summing {
		b.send.SetLabel("Summing Up…")
	} else {
		b.send.SetLabel("Send to Main")
	}
}

// sideState is what is kept of it.
func (c *Conversation) sideState() *project.Side {
	if c.side == nil {
		return nil
	}
	s := *c.side
	return &s
}
