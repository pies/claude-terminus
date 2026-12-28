package ui

import (
	"fmt"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/server"
	"claude-terminus/internal/shell"
)

// shellCmd is a ! command that runs: a shell.Command, or one in the server.
type shellCmd interface {
	Text(last int) string
	Hidden() bool
	Type(text string)
	Interrupt()
	Hangup()
}

const shellLines = 20 // shown of a command that runs

// shellRow is a ! command and its output. While it runs there is a line to type answers in.
type shellRow struct {
	*gtk.ListBoxRow
	box     *gtk.Box
	command string
	cmd     shellCmd // nil once it has ended
	out     *gtk.Label
	input   *gtk.Entry
}

func newShellRow(command string) *shellRow {
	r := &shellRow{box: vbox(4, "conv-shell"), command: command}
	line := hbox(8)
	mark := label("!", "conv-shell-mark")
	mark.SetVAlign(gtk.AlignStart)
	cmd := wrapped(clean(command))
	cmd.SetSelectable(true)
	line.Append(mark)
	line.Append(cmd)
	r.box.Append(line)
	r.ListBoxRow = row(r.box, "conv-user-row")
	return r
}

func outputLabel(text, css string) *gtk.Label {
	l := label(clean(text), css)
	l.SetWrap(true)
	l.SetWrapMode(pango.WrapChar)
	l.SetSelectable(true)
	l.SetMarginStart(18)
	return l
}

// finish shows the whole output, instead of the line for answers.
func (r *shellRow) finish(out, errText string) {
	if r.input != nil {
		r.box.Remove(r.input)
		r.box.Remove(r.out)
		r.input, r.out = nil, nil
	}
	if out != "" {
		r.box.Append(outputLabel(cutLines(out, 50), "dim-label"))
	}
	if errText != "" {
		r.box.Append(outputLabel(cutLines(errText, 50), "error"))
	}
}

// update shows the end of the output so far, and hides what is typed if it is a password.
func (r *shellRow) update() {
	if r.cmd == nil || r.input == nil {
		return
	}
	text := clean(r.cmd.Text(shellLines))
	if r.out.Text() != text {
		r.out.SetText(text)
	}
	r.out.SetVisible(text != "")
	hidden := r.cmd.Hidden()
	if r.input.Visibility() == hidden {
		r.input.SetVisibility(!hidden)
		if hidden {
			r.input.SetPlaceholderText("Password (hidden)")
		} else {
			r.input.SetPlaceholderText(answerHint)
		}
	}
}

const answerHint = "Type an answer for the command, Enter sends it"

// runShell runs a ! command, and gives Claude what it showed.
func (c *Conversation) runShell(command string) {
	if c.far != nil {
		c.far.call(server.Call{Do: "shell", Text: command}, nil)
		return
	}
	r := c.liveShell(command)
	cmd, err := shell.Start(claude.Shell(), command, c.S.Cwd, c.env(),
		func() { c.later(r.update) },
		func(code int) { c.later(func() { c.shellDone(r, code) }) })
	if err != nil {
		r.finish("", err.Error())
		return
	}
	r.cmd, c.running = cmd, r
	c.Changed()
	c.Focus()
}

// liveShell adds the row of a command that runs, with a line for answers.
func (c *Conversation) liveShell(command string) *shellRow {
	r := newShellRow(command)
	r.out = outputLabel("", "dim-label")
	r.out.SetVisible(false)
	r.input = gtk.NewEntry()
	r.input.SetCSSClasses([]string{"conv-shell-input"})
	r.input.SetHasFrame(false)
	r.input.SetMarginStart(18)
	r.input.SetPlaceholderText(answerHint)
	r.input.ConnectActivate(func() {
		if r.cmd != nil {
			r.cmd.Type(r.input.Text() + "\r")
			r.input.SetText("")
		}
	})
	keys := gtk.NewEventControllerKey()
	keys.SetPropagationPhase(gtk.PhaseCapture)
	keys.ConnectKeyPressed(func(key, _ uint, state gdk.ModifierType) bool {
		ctrl := state&gtk.AcceleratorGetDefaultModMask() == gdk.ControlMask
		_, _, selected := r.input.SelectionBounds()
		switch {
		case r.cmd == nil:
			return false
		case ctrl && key == gdk.KEY_c && !selected && !c.copySelected(), isKey("prompt.stop", key, state):
			r.cmd.Interrupt()
		case ctrl && key == gdk.KEY_c:
			return !selected
		case ctrl && key == gdk.KEY_d && r.input.Text() == "":
			r.cmd.Type("\x04")
		default:
			return false
		}
		return true
	})
	control(r.input, keys)
	r.box.Append(r.out)
	r.box.Append(r.input)
	c.stick = true
	c.add(r)
	return r
}

func (c *Conversation) shellDone(r *shellRow, code int) {
	out, errText := r.cmd.Text(0), ""
	switch code {
	case 0:
	case -1, 130:
		errText = "Stopped"
	default:
		errText = fmt.Sprintf("Exit code %d", code)
	}
	r.cmd, c.running = nil, nil
	if c.closed {
		return
	}
	focused := r.input.StateFlags()&gtk.StateFlagFocusWithin != 0
	if focused {
		c.entry.GrabFocus()
	}
	r.finish(out, errText)
	c.S.ShellResult(r.command, out, errText, claude.RespondsToShell(c.Account))
	c.Changed()
}

// setShell: the prompt is a command for the shell. "!" at its start, as in the terminal.
func (c *Conversation) setShell(on bool) {
	c.shell = on
	if on {
		c.mark.SetText("!")
		c.promptBox.AddCSSClass("shell")
		c.suggest.hide()
	} else {
		c.mark.SetText("❯")
		c.promptBox.RemoveCSSClass("shell")
	}
}
