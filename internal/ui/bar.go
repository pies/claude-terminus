package ui

import (
	"fmt"
	"math"
	"strings"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"claude-terminus/internal/claude"
)

var modeNames = map[string]string{"default": "Manual mode", "auto": "Auto mode", "plan": "Plan mode",
	"acceptEdits": "Accept edits", "bypassPermissions": "Bypass permissions", "dontAsk": "Don't ask"}

// sessionBar is the line under a conversation: mode, model, context, what is going on.
type sessionBar struct {
	thinking *gtk.Button // says that thinking is off
	*gtk.Box
	s                                                           *claude.Session
	closed                                                      func() // a menu has closed
	chosen                                                      func(model string)
	choice                                                      func() string // the model's name in the list
	computer                                                    string        // the other one it runs on, or ""
	showTasks                                                   func()        // what runs in the background
	mode                                                        *gtk.Button
	modelBtn                                                    *gtk.MenuButton
	model, context, turns, folder, activity, todo, tasks, spent *gtk.Label
}

func newSessionBar(s *claude.Session, compact, closed func(), chosen func(model string)) *sessionBar {
	b := &sessionBar{Box: hbox(14, "session-bar"), s: s, closed: closed, chosen: chosen}
	b.mode = gtk.NewButton()
	b.mode.SetCSSClasses([]string{"flat", "session-mode"})
	b.mode.SetVAlign(gtk.AlignCenter)
	b.mode.SetFocusOnClick(false)
	keyTip(b.mode, "Permission mode: click to switch", "prompt.mode")
	b.mode.ConnectClicked(s.CycleMode)
	b.model = label("", "heading")
	b.modelBtn = gtk.NewMenuButton()
	b.modelBtn.SetChild(b.model)
	b.modelBtn.SetCSSClasses([]string{"flat", "session-model"})
	b.modelBtn.SetVAlign(gtk.AlignCenter)
	keyTip(b.modelBtn, "Switch model", "prompt.model")
	b.modelBtn.SetCreatePopupFunc(func(*gtk.MenuButton) { b.fillModels() })
	b.thinking = gtk.NewButtonWithLabel("No thinking")
	b.thinking.SetCSSClasses([]string{"flat", "session-mode", "dim-label"})
	b.thinking.SetVAlign(gtk.AlignCenter)
	b.thinking.SetFocusOnClick(false)
	keyTip(b.thinking, "It doesn't think before it answers: click to turn thinking on", "prompt.thinking")
	b.thinking.ConnectClicked(func() { s.SetThinking(true) })
	b.context = label("", "numeric")
	click := gtk.NewGestureClick()
	click.ConnectPressed(func(n int, _, _ float64) {
		if n == 2 && s.Out != nil && !s.Busy {
			compact()
		}
	})
	control(b.context, click)
	b.turns = label("", "numeric")
	b.turns.SetTooltipText("Prompts sent since the session was opened")
	b.folder = label("")
	b.folder.SetEllipsize(pango.EllipsizeMiddle)
	b.folder.SetMaxWidthChars(28)
	b.activity = label("")
	b.activity.SetEllipsize(pango.EllipsizeEnd)
	b.todo = label("", "success", "numeric")
	b.todo.SetEllipsize(pango.EllipsizeEnd)
	b.tasks = label("", "success")
	b.tasks.SetTooltipText("Click to see what runs in the background: an agent opens at the right")
	b.tasks.SetCursorFromName("pointer")
	tasks := gtk.NewGestureClick()
	tasks.ConnectReleased(func(int, float64, float64) {
		if b.showTasks != nil {
			idle(b.showTasks)
		}
	})
	control(b.tasks, tasks)
	gap := hbox(0)
	gap.SetHExpand(true)
	b.spent = label("", "dim-label", "numeric")
	b.spent.SetTooltipText("Tokens used by this session's model calls")
	for _, w := range []gtk.Widgetter{b.mode, b.modelBtn, b.thinking, b.context, b.turns, b.folder, b.activity, b.todo, b.tasks, gap, b.spent} {
		b.Append(w)
	}
	b.update()
	return b
}

func kilo(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1000:
		return fmt.Sprintf("%dk", int(math.Round(float64(n)/1000)))
	}
	return fmt.Sprint(n)
}

func show(l *gtk.Label, text string) {
	l.SetText(text)
	l.SetVisible(text != "")
}

func (b *sessionBar) update() {
	s := b.s
	name := modeNames[s.Mode]
	if name == "" {
		name = s.Mode
	}
	css := []string{"flat", "session-mode", "mode-" + s.Mode}
	switch s.Mode {
	case "":
		name = "Mode"
	case "default":
		name = "⏸ " + name
	default:
		name = "⏵⏵ " + name
	}
	b.mode.SetLabel(name)
	b.mode.SetCSSClasses(css)
	model := claude.ModelName(s.Model)
	if model == "" {
		model = "Model"
	}
	b.model.SetText(model)
	b.thinking.SetVisible(s.NoThinking && !s.AlwaysThinks())

	used, size := s.ContextUsed, s.ContextWindow()
	pct := 100 * float64(used) / float64(size)
	b.context.SetVisible(used > 0)
	b.context.SetText(fmt.Sprintf("%c %.0f%%", []rune("○◔◑◕●")[min(4, int(math.Round(pct/25)))], pct))
	level := "success"
	if pct >= 85 {
		level = "error"
	} else if pct >= 60 {
		level = "warning"
	}
	b.context.SetCSSClasses([]string{"numeric", level})
	b.context.SetTooltipText(fmt.Sprintf("Context: %s of %s tokens\nDouble-click to compact", kilo(used), kilo(size)))

	b.turns.SetText(fmt.Sprintf("↻ %d", s.Turns))
	folder, tip := "▸ "+claude.Base(s.Cwd), s.Cwd
	if b.computer != "" {
		folder, tip = b.computer+" "+folder, "On "+b.computer+", in "+s.Cwd
	}
	b.folder.SetText(folder)
	b.folder.SetTooltipText(tip)
	switch {
	case s.State() == "error":
		b.activity.SetCSSClasses([]string{"error"})
		show(b.activity, strings.SplitN(s.Error, "\n", 2)[0])
		b.activity.SetTooltipText(s.Error)
	case s.Compacting:
		b.activity.SetCSSClasses([]string{"accent"})
		show(b.activity, "Compacting…")
	default:
		show(b.activity, "")
	}
	todo := ""
	if st := s.StepOf(""); st != nil && st.Done < st.Count {
		todo = strings.TrimSpace(fmt.Sprintf("☐ %d/%d %s", st.Step, st.Count, st.Current))
	}
	show(b.todo, todo)
	tasks := s.BackgroundText()
	if tasks != "" {
		tasks = "● " + tasks
	}
	show(b.tasks, tasks)
	spent := ""
	if n := s.Tokens(); n > 0 {
		spent = "Tokens used: " + kilo(n)
	}
	show(b.spent, spent)
}

// fillModels lists the models Claude Code offers, the current one ticked.
func (b *sessionBar) fillModels() {
	box := vbox(2)
	pop := gtk.NewPopover()
	pop.ConnectClosed(b.closed)
	// The default is in the list twice: by its name too.
	now := ""
	for _, m := range b.s.Models {
		if m.ResolvedModel == b.s.Model && (now == "" || m.Value == b.choice()) {
			now = m.Value
		}
	}
	for _, m := range b.s.Models {
		line := hbox(8)
		tick := gtk.NewImageFromIconName("object-select-symbolic")
		if m.Value != now {
			tick.SetOpacity(0)
		}
		line.Append(tick)
		line.Append(label(m.DisplayName))
		item := gtk.NewButton()
		item.SetCSSClasses([]string{"flat", "model-item"})
		item.SetChild(line)
		item.SetTooltipText(m.Description)
		item.ConnectClicked(func() {
			pop.Popdown()
			b.s.SetModel(m)
			b.chosen(m.Value)
		})
		box.Append(item)
	}
	if len(b.s.Models) == 0 {
		box.Append(label("The session is not running.", "dim-label"))
	}
	pop.SetChild(box)
	b.modelBtn.SetPopover(pop)
}
