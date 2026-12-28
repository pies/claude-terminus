package ui

import (
	"cmp"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/project"
	"claude-terminus/internal/running"
	"claude-terminus/internal/server"
)

// The Running tool window (tools.go), at the right's lower half unless moved: every Claude session
// that runs on this computer, in this app or another, and on the computers it is paired with
// (computers.go), as a tree: the computer, the app, the session; or only the sessions. Read again every three seconds
// while it shows.

const runningEvery = 3000 // ms

type runningView struct {
	w      *Window
	total  *gtk.Label // how many sessions
	uses   *gtk.Label // what they use together
	flat   *gtk.ToggleButton
	list   *gtk.ListBox
	scroll *gtk.ScrolledWindow
	empty  *gtk.Label
	rows   []*runningRow
	groups map[string]*groupRow // the computers and the apps, by the key of their line
	folded map[string]bool
	reader running.Reader // used by one goroutine at a time
	shown  bool
	round  int // of showing it: the timer of an earlier one ends
	busy   bool
	over   *server.Overview
	here   []*running.Session // on this computer, as last read
}

// runningRow is a session's row. It stays, and its texts change.
type runningRow struct {
	*gtk.ListBoxRow
	s                       *running.Session
	conv                    *Conversation // its tab, if it has one here
	icon                    *gtk.Image
	spinner                 *adw.Spinner
	title, aws, check, uses *gtk.Label
	stop                    *gtk.Button
	pause, play             *gtk.Button // or neither
	arrow                   *gtk.Button // shows its processes
	open                    bool
	under                   *gtk.Box // the processes: lines are used again, and hidden when there are fewer
	lines                   []*processLine
	stopping                bool
}

type processLine struct {
	box           *gtk.Box
	command, uses *gtk.Label
}

// groupRow is the row of a computer or of an app. A click folds it.
type groupRow struct {
	*gtk.ListBoxRow
	key         string
	arrow       *gtk.Image
	title, uses *gtk.Label
}

// runningLine is a line of the tree: a computer (depth 0) or an app (1) with all its sessions, or
// a session (2).
type runningLine struct {
	depth     int
	key, text string // of a computer or an app
	sessions  []*running.Session
	note      string // instead of what they use
}

// runningTree sorts the sessions by computer, this one first, and app; those of an app stay in their order.
func runningTree(all []*running.Session) (out []runningLine) {
	all = slices.Clone(all)
	slices.SortStableFunc(all, func(a, b *running.Session) int {
		return cmp.Or(boolInt(a.Far != "")-boolInt(b.Far != ""), cmp.Compare(a.Host, b.Host), cmp.Compare(appText(a), appText(b)))
	})
	host, app := -1, -1 // the lines of the last ones
	for i, s := range all {
		newHost := i == 0 || all[i-1].Host != s.Host
		if newHost {
			host = len(out)
			out = append(out, runningLine{0, s.Host, s.Host, nil, ""})
		}
		if newHost || appText(all[i-1]) != appText(s) {
			app = len(out)
			out = append(out, runningLine{1, s.Host + "\n" + appText(s), appText(s), nil, ""})
		}
		out[host].sessions = append(out[host].sessions, s)
		out[app].sessions = append(out[app].sessions, s)
		out = append(out, runningLine{2, "", "", []*running.Session{s}, ""})
	}
	return out
}

// runningFlat are only the sessions, the one started last first.
func runningFlat(all []*running.Session) (out []runningLine) {
	all = slices.Clone(all)
	slices.SortStableFunc(all, func(a, b *running.Session) int {
		return cmp.Or(b.Since.Compare(a.Since), cmp.Compare(a.Host, b.Host), cmp.Compare(a.Pid, b.Pid))
	})
	for _, s := range all {
		out = append(out, runningLine{2, "", "", []*running.Session{s}, ""})
	}
	return out
}

func newRunningView(w *Window, tw *toolWindow) *runningView {
	v := &runningView{w: w, total: label("", "todo-quiet"), uses: label("", "todo-quiet"), flat: gtk.NewToggleButton(), list: gtk.NewListBox(), scroll: gtk.NewScrolledWindow(),
		groups: map[string]*groupRow{}, folded: map[string]bool{},
		empty: wrapped("No Claude session runs.", "dim-label", "running-empty")}
	name := label("Running", "heading", "tool-title")
	tw.head.Append(name)
	for _, l := range []*gtk.Label{v.total, v.uses} {
		l.SetEllipsize(pango.EllipsizeEnd)
		tw.head.Append(l)
	}
	gap := hbox(0)
	gap.SetHExpand(true)
	tw.head.Append(gap)
	v.flat.SetIconName("view-list-symbolic")
	v.flat.SetTooltipText("Only the sessions, without computers and apps")
	v.flat.AddCSSClass("flat")
	v.flat.SetVAlign(gtk.AlignCenter)
	v.flat.SetFocusOnClick(false)
	v.flat.ConnectToggled(func() {
		setClass(v.list, "running-flat", v.flat.Active())
		if v.shown {
			v.refill()
		}
		w.app.Save()
	})
	tw.head.Append(v.flat)
	tw.parts = func() []toolPart {
		return []toolPart{{"name", "Name", name}, {"count", "Count", v.total}, {"uses", "Memory and CPU", v.uses}, {"flat", "Flat List Button", v.flat}}
	}
	v.list.SetSelectionMode(gtk.SelectionNone)
	v.list.AddCSSClass("running-list")
	v.list.ConnectRowActivated(func(r *gtk.ListBoxRow) {
		i := r.Index()
		for _, g := range v.groups {
			if g.Index() == i {
				v.folded[g.key] = !v.folded[g.key]
				v.fold()
				return
			}
		}
		for _, o := range v.rows {
			if o.Index() == i {
				v.open(o)
				return
			}
		}
	})
	v.scroll.SetChild(v.list)
	v.scroll.SetVExpand(true)
	v.scroll.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	v.empty.SetVisible(false)
	tw.body.Append(v.empty)
	tw.body.Append(v.scroll)
	tw.prepare = v.resume
	tw.hidden = func() { v.shown = false }
	return v
}

// resume reads what runs, again and again while it shows.
func (v *runningView) resume() bool {
	if v.shown {
		return true
	}
	v.shown = true
	v.round++
	round := v.round
	tick := func() bool {
		if !v.shown || v.round != round || !slices.Contains(v.w.app.windows, v.w) { // hidden, or its window closed
			return false
		}
		v.read()
		return true
	}
	idle(func() {
		tick()
		after(500, func() bool { tick(); return false }) // the CPU used is known from the second time on
		after(runningEvery, tick)
	})
	return true
}

func (v *runningView) read() {
	if v.busy {
		return
	}
	v.busy = true
	go func() {
		all := v.reader.Read()
		over := v.w.app.link.overview()
		idle(func() {
			v.busy = false
			if v.shown {
				v.over, v.here = over, all
				v.refill()
			}
		})
	}()
	v.w.app.readComputers(false, nil)
	for _, c := range v.w.app.computers {
		c.ask(func() {
			if v.shown {
				v.refill()
			}
		})
	}
}

// refill shows what is known of this computer and of the others.
func (v *runningView) refill() {
	all := slices.Clone(v.here)
	for _, c := range v.w.app.computers {
		if there := c.running.Load(); there != nil {
			all = append(all, *there...)
		}
	}
	v.fill(all)
}

// lines are the tree with the computers that have no session to show.
func (v *runningView) lines(all []*running.Session) []runningLine {
	if v.flat.Active() {
		return runningFlat(all)
	}
	out := runningTree(all)
	for _, c := range v.w.app.computers {
		if slices.ContainsFunc(all, func(s *running.Session) bool { return s.Far == c.id() }) {
			continue
		}
		note := "No sessions"
		if c.running.Load() == nil {
			note = "Not connected"
		}
		out = append(out, runningLine{0, c.Name, c.Name, nil, note})
	}
	return out
}

// fill shows the sessions. The rows of those that still run stay.
func (v *runningView) fill(all []*running.Session) {
	type process struct {
		computer string
		pid      int
	}
	old, oldGroups := map[process]*runningRow{}, v.groups
	for _, r := range v.rows {
		old[process{r.s.Far, r.s.Pid}] = r
	}
	v.rows, v.groups = nil, map[string]*groupRow{}
	var rows []*gtk.ListBoxRow
	for _, line := range v.lines(all) {
		if line.depth < 2 {
			g := oldGroups[line.key]
			if g == nil {
				g = newGroupRow(line)
				v.list.Append(g)
			}
			delete(oldGroups, line.key)
			v.groups[line.key] = g
			setText(g.uses, cmp.Or(line.note, groupText(line.sessions)))
			rows = append(rows, g.ListBoxRow)
			continue
		}
		s := line.sessions[0]
		at := process{s.Far, s.Pid}
		r := old[at]
		if r == nil || !r.s.Same(s) {
			r = v.newRow()
			v.list.Append(r)
		} else {
			delete(old, at)
		}
		r.s = s
		v.rows = append(v.rows, r)
		rows = append(rows, r.ListBoxRow)
		v.show(r)
	}
	for _, r := range old {
		v.list.Remove(r)
		takeApart(r)
	}
	for _, g := range oldGroups {
		v.list.Remove(g)
		takeApart(g)
	}
	for i, r := range rows {
		if r.Index() != i {
			v.list.Remove(r)
			v.list.Insert(r, i)
		}
	}
	v.fold()
	total, uses := "", ""
	if len(all) > 0 {
		total, uses = plural(len(all), "session"), groupText(all)
	}
	setText(v.total, total)
	setText(v.uses, uses)
	v.empty.SetVisible(len(rows) == 0)
	v.scroll.SetVisible(len(rows) > 0)
}

// fold hides what is in the folded groups.
func (v *runningView) fold() {
	for key, g := range v.groups {
		host, _, isApp := strings.Cut(key, "\n")
		g.SetVisible(!isApp || !v.folded[host])
		icon := "pan-down-symbolic"
		if v.folded[key] {
			icon = "pan-end-symbolic"
		}
		if g.arrow.IconName() != icon {
			g.arrow.SetFromIconName(icon)
		}
	}
	for _, r := range v.rows {
		r.SetVisible(v.flat.Active() || !v.folded[r.s.Host] && !v.folded[r.s.Host+"\n"+appText(r.s)])
	}
}

func newGroupRow(l runningLine) *groupRow {
	g := &groupRow{key: l.key, arrow: gtk.NewImage(), title: label(l.text), uses: label("", "dim-label", "caption")}
	line := hbox(6)
	line.Append(g.arrow)
	if l.depth == 0 {
		line.Append(gtk.NewImageFromIconName("computer-symbolic"))
		g.title.AddCSSClass("heading")
	}
	g.title.SetEllipsize(pango.EllipsizeEnd)
	g.title.SetHExpand(true)
	line.Append(g.title)
	line.Append(g.uses)
	g.ListBoxRow = row(line, "running-group", fmt.Sprintf("running-depth%d", l.depth))
	g.SetActivatable(true)
	return g
}

// groupText is what the sessions of a group use together.
func groupText(all []*running.Session) string {
	var memory int64
	cpu, known := 0.0, false
	for _, s := range all {
		memory += s.Memory
		if s.CPU >= 0 {
			cpu, known = cpu+s.CPU, true
		}
	}
	text := bytesText(memory)
	if known {
		text += fmt.Sprintf(" · %.0f%% CPU", cpu)
	}
	return text
}

func (v *runningView) newRow() *runningRow {
	r := &runningRow{icon: gtk.NewImage(), spinner: adw.NewSpinner(), title: label("", "heading"), aws: label("AWS", "caption", "running-aws"), check: label("To-do check", "caption", "running-check"), uses: label("", "dim-label", "caption")}
	line := hbox(8)
	r.arrow = iconButton("pan-end-symbolic", "Show its processes", func() {
		r.open = !r.open
		r.showProcesses()
	})
	r.arrow.SetVAlign(gtk.AlignStart)
	line.Append(r.arrow)
	r.icon.SetSizeRequest(16, 16)
	r.icon.SetVAlign(gtk.AlignStart)
	r.spinner.SetSizeRequest(16, 16)
	r.spinner.SetVAlign(gtk.AlignStart)
	line.Append(r.icon)
	line.Append(r.spinner)
	texts := vbox(2)
	texts.SetHExpand(true)
	name := hbox(6)
	name.Append(r.title)
	name.Append(r.aws)
	name.Append(r.check)
	r.check.SetTooltipText("Your to-do list started it to look into a task. It is told to change nothing, and closes when it is done")
	texts.Append(name)
	texts.Append(r.uses)
	r.under = vbox(1, "running-processes")
	r.under.SetVisible(false)
	texts.Append(r.under)
	for _, l := range []*gtk.Label{r.title, r.uses, r.aws, r.check} {
		l.SetEllipsize(pango.EllipsizeEnd)
	}
	line.Append(texts)
	r.pause = iconButton("media-playback-pause-symbolic", "Pause: stop what Claude does now, like Esc", func() { v.pause(r) })
	r.play = iconButton("media-playback-start-symbolic", "Go on: send “continue”", func() { v.goOn(r) })
	r.stop = iconButton("window-close-symbolic", "Close: stop this session. Its conversation is kept", func() { v.stop(r, false) })
	buttons := hbox(2)
	for _, b := range []*gtk.Button{r.pause, r.play, r.stop} {
		b.SetVAlign(gtk.AlignStart)
		buttons.Append(b)
	}
	line.Append(buttons)
	r.ListBoxRow = row(line, "running-row")
	return r
}

// showProcesses lists the session's processes in its row, if it is unfolded.
func (r *runningRow) showProcesses() {
	icon, tip := "pan-end-symbolic", "Show its processes"
	if r.open {
		icon, tip = "pan-down-symbolic", "Hide its processes"
	}
	if r.arrow.IconName() != icon {
		r.arrow.SetIconName(icon)
		r.arrow.SetTooltipText(tip)
	}
	r.under.SetVisible(r.open)
	if !r.open {
		return
	}
	for i, p := range r.s.Processes {
		if i == len(r.lines) {
			l := &processLine{box: hbox(8), command: label("", "caption"), uses: label("", "dim-label", "caption")}
			l.command.SetEllipsize(pango.EllipsizeEnd)
			l.command.SetHExpand(true)
			l.box.Append(l.command)
			l.box.Append(l.uses)
			r.under.Append(l.box)
			r.lines = append(r.lines, l)
		}
		l := r.lines[i]
		l.box.SetVisible(true)
		l.command.SetMarginStart(10 * min(p.Depth, 6))
		setText(l.command, p.Command)
		setText(l.uses, processUses(p))
		if tip := fmt.Sprintf("%s\nProcess %d", p.Command, p.Pid); l.box.TooltipText() != tip {
			l.box.SetTooltipText(tip)
		}
	}
	for i := len(r.s.Processes); i < len(r.lines); i++ {
		r.lines[i].box.SetVisible(false)
	}
}

func processUses(p running.Process) string {
	text := bytesText(p.Memory)
	if p.CPU >= 0 {
		text += fmt.Sprintf(" · %.0f%%", p.CPU)
	}
	return text
}

// show puts in a row how its session is now.
func (v *runningView) show(r *runningRow) {
	s := r.s
	r.conv = nil
	for c := range v.w.app.conversations() {
		if c.S.ID == s.ID && s.Ours() && (c.computer == nil && s.Far == "" || c.computer != nil && c.computer.id() == s.Far) {
			r.conv = c
		}
	}
	state, text := runningState(s.Status), ""
	title := cmp.Or(s.Name, claude.Base(s.Cwd))
	if c := r.conv; c != nil {
		title = c.Label()
		var i int
		if i, text = c.tabState(); tabStates[i].name != "" {
			state = tabStates[i].name
		}
	} else if st := v.serverState(s); st != nil {
		title, state = cmp.Or(st.Title, title), cmp.Or(st.State, state)
	}
	st := tabStates[max(slices.IndexFunc(tabStates, func(t struct{ name, icon, css, text, count string }) bool { return t.name == state }), 0)]
	r.spinner.SetVisible(st.name == "working")
	r.icon.SetVisible(st.name != "working")
	if st.icon != "" {
		r.icon.SetFromIconName(st.icon)
	} else {
		r.icon.Clear()
	}
	for _, t := range tabStates {
		if t.css != "" {
			setClass(r.icon, t.css, t.css == st.css)
		}
	}
	setText(r.title, title)
	of := v.serverState(s)
	r.check.SetVisible(of != nil && of.Check)
	r.aws.SetVisible(s.AWS) // the tooltip says of which profile
	busy, paused := v.turn(r)
	uses := usesText(s)
	if v.flat.Active() { // the tree says it above
		uses = appText(s) + " · " + uses
		if len(v.w.app.computers) > 0 {
			uses = s.Host + " · " + uses
		}
	}
	switch {
	case r.stopping:
		uses = "Stopping…"
	case paused:
		uses = "Paused · " + uses
	}
	setText(r.uses, uses)
	r.pause.SetVisible(busy)
	r.play.SetVisible(paused)
	for _, b := range []*gtk.Button{r.pause, r.play, r.stop} {
		b.SetSensitive(!r.stopping)
	}
	r.showProcesses()
	r.SetActivatable(r.conv != nil && r.conv.pane != nil || r.conv == nil && v.serverState(s) != nil)
	setTip(r.ListBoxRow, runningTip(s, v.pathOf(s), cmp.Or(text, st.text, st.count), r.Activatable()))
}

func setText(l *gtk.Label, text string) {
	if l.Text() != text {
		l.SetText(text)
	}
}

func setTip(r *gtk.ListBoxRow, text string) {
	if r.TooltipText() != text {
		r.SetTooltipText(text)
	}
}

// runningState is the state (of tabStates) for what Claude Code says of a session.
func runningState(status string) string {
	switch status {
	case "busy":
		return "working"
	case "waiting":
		return "waiting"
	}
	return "idle"
}

// appText is the app a session runs in, with the terminal's name.
func appText(s *running.Session) string {
	if s.In != "" && s.App == running.Terminal && s.In != running.Terminal {
		return "Terminal (" + s.In + ")"
	}
	return s.App
}

func usesText(s *running.Session) string {
	text := bytesText(s.Memory)
	if s.CPU >= 0 {
		text += fmt.Sprintf(" · %.0f%% CPU", s.CPU)
	}
	if s.Others > 0 {
		text += " · " + plural(s.Others, "process")
	}
	return text
}

func runningTip(s *running.Session, path, state string, opens bool) string {
	lines := []string{state, "In " + path, "Started " + claude.Ago(s.Since) + ", process " + fmt.Sprint(s.Pid)}
	if s.App == running.Nested && s.In != "" {
		lines = append(lines, "Started by the session “"+s.In+"”")
	}
	if s.Account != "" {
		lines = append(lines, "Account: "+s.Account)
	}
	switch {
	case s.Profile != "":
		lines = append(lines, "Has the AWS credentials of "+s.Profile)
	case s.AWS:
		lines = append(lines, "Has AWS credentials from a vault")
	}
	if s.Others > 0 {
		lines = append(lines, "Memory and CPU are with the "+plural(s.Others, "process")+" it started")
	}
	if opens {
		lines = append(lines, "Click to go to it")
	}
	return strings.Join(slices.DeleteFunc(lines, func(l string) bool { return l == "" }), "\n")
}

func (v *runningView) pathOf(s *running.Session) string {
	if c := v.w.app.computer(s.Far); c != nil {
		return c.shortPath(s.Cwd)
	}
	return claude.ShortPath(s.Cwd)
}

func bytesText(n int64) string {
	if mb := float64(n) / (1 << 20); mb < 1000 {
		return fmt.Sprintf("%.0f MB", mb)
	}
	return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
}

// linkOf is the connection to the server of the session's computer.
func (v *runningView) linkOf(s *running.Session) *link {
	if c := v.w.app.computer(s.Far); c != nil {
		return &c.link
	}
	return &v.w.app.link
}

// serverState is what the app's server says of a session of its own; nil: it is not one.
func (v *runningView) serverState(s *running.Session) *server.State {
	over := v.over
	if c := v.w.app.computer(s.Far); c != nil {
		over = c.link.over.Load()
	}
	if over == nil || s.App != running.Server {
		return nil
	}
	for _, st := range over.Sessions {
		if st.ID == s.ID {
			return st
		}
	}
	return nil
}

// windowOf is where to open a session that has no tab: the window of the project whose folder it
// is in, else of one it was opened in before, else w.
func (w *Window) windowOf(id, cwd string) *Window {
	best, depth := (*Window)(nil), -1
	for _, o := range append([]*Window{w}, w.app.windows...) {
		if o.closing || o.project == nil || o.project.Folder == "" {
			continue
		}
		if in := (&project.Project{Folder: o.project.Folder}); in.Has("", cwd) && len(in.Folder) > depth {
			best, depth = o, len(in.Folder)
		}
	}
	if best != nil {
		return best
	}
	for _, o := range append([]*Window{w}, w.app.windows...) {
		if !o.closing && o.project != nil && slices.Contains(o.project.Sessions, id) {
			return o
		}
	}
	return w
}

// open goes to the session's tab, or opens one for a session that runs in the server without, in
// its project's window.
func (v *runningView) open(r *runningRow) {
	if r.conv != nil {
		v.w.app.focus(r.conv)
	} else if st := v.serverState(r.s); st == nil {
		return
	} else if c := v.w.app.computer(r.s.Far); c != nil {
		v.w.openThere(c, st.ID, st.Cwd, st.Title, st.Account, v.w.inTab)
	} else {
		v.w.windowOf(st.ID, st.Cwd).OpenSession(&claude.SessionInfo{ID: st.ID, Cwd: st.Cwd, Title: st.Title}, st.Account, "")
		if c := v.w.app.session(st.ID); c != nil {
			v.w.app.focus(c)
		}
	}
}

// turn is whether Claude works in the session, or was stopped by the user and can go on. Both are
// false for a session of another app, which can't be told.
func (v *runningView) turn(r *runningRow) (busy, paused bool) {
	if c := r.conv; c != nil {
		return c.S.Busy, !c.S.Busy && c.S.Interrupted && c.pane != nil && (c.far != nil || c.S.Out != nil)
	}
	if st := v.serverState(r.s); st != nil {
		return st.Busy, !st.Busy && st.Interrupted
	}
	return false, false
}

func (v *runningView) pause(r *runningRow) {
	if r.conv != nil {
		r.conv.S.Interrupt()
	} else if st := v.serverState(r.s); st != nil {
		v.tell(r.s, server.Call{Do: "interrupt", Key: st.Key})
	}
	v.soon()
}

func (v *runningView) goOn(r *runningRow) {
	if _, paused := v.turn(r); !paused {
		return
	}
	const text = "continue"
	if c := r.conv; c != nil {
		images := c.images // of a prompt being written: not for this one
		c.images = nil
		c.send(text)
		c.images = images
		c.showImages()
	} else if st := v.serverState(r.s); st != nil {
		v.tell(r.s, server.Call{Do: "prompt", Key: st.Key, Prompt: &server.Prompt{Key: newID(), Text: text}})
	}
	v.soon()
}

// tell has the server do something with a session that has no tab here.
func (v *runningView) tell(s *running.Session, call server.Call) {
	l := v.linkOf(s)
	go func() {
		if err := l.tell(call); err != nil {
			idle(func() { v.w.say("That Didn't Work", err.Error()) })
		}
	}()
}

// soon reads again once what was asked for is likely done.
func (v *runningView) soon() {
	after(400, func() bool {
		if v.shown {
			v.read()
		}
		return false
	})
}

// stop ends a session; asked first if it works, or is another app's.
func (v *runningView) stop(r *runningRow, force bool) {
	name, busy := r.title.Text(), r.spinner.Visible() || runningState(r.s.Status) == "waiting"
	switch c := r.conv; {
	case force:
	case c != nil && c.pane != nil && c.computer == nil: // as the tab's own cross does, which asks too
		view := c.pane.view
		view.ClosePage(view.Page(c))
		v.soon()
		return
	case busy:
		v.w.ask("Stop “"+name+"”?", "It is working. What it does now is cut short. The conversation is kept, and you can go on with it later.", "Stop",
			func(yes bool) { v.stopIf(yes, r, false) })
		return
	case !r.s.Ours():
		v.w.ask("Stop “"+name+"”?", "It runs in another app ("+appText(r.s)+"). The conversation is kept, but not what is typed there and not sent.", "Stop",
			func(yes bool) { v.stopIf(yes, r, false) })
		return
	}
	v.stopIf(true, r, force)
}

func (v *runningView) stopIf(yes bool, r *runningRow, force bool) {
	if !yes || r.stopping {
		return
	}
	s, name := r.s, r.title.Text()
	slog.Info("stopping a session", "session", s.ID, "pid", s.Pid, "app", s.App, "force", force)
	r.stopping = true
	v.show(r)
	key := ""
	if st := v.serverState(s); st != nil {
		key = st.Key
	}
	if c := r.conv; c != nil && c.proc != nil && c.computer == nil && !force { // one without a tab
		c.proc.Stop()
		key = ""
	}
	asked := key != "" || r.conv != nil && !force
	l := v.linkOf(s)
	go func() {
		if key != "" && !force {
			l.tell(server.Call{Do: "close", Key: key})
		}
		var err error
		if s.Far != "" { // its computer looks whether the process is gone
			err = l.endThere(s, force, key != "")
		} else if !asked || !s.Ends() {
			err = s.Stop(force)
		}
		idle(func() {
			r.stopping = false
			switch {
			case errors.Is(err, running.ErrStays) && !force:
				v.w.ask("“"+name+"” Didn't Stop", "Stop it by force? It gets no time to finish what it writes.", "Force Stop",
					func(yes bool) { v.stopIf(yes, r, true) })
			case err != nil:
				v.w.say("“"+name+"” Wasn't Stopped", err.Error())
			}
			v.read()
		})
	}()
}
