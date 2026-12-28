package ui

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"claude-terminus/internal/markdown"
	"claude-terminus/internal/todo"
)

// The rows of the To Do list: a theme's heading, a task with its subtasks, its links, what it
// waits for, and the days' closed things and Claude's questions.

func (v *todoView) heading(name, note string, folded bool, count int, click func()) (*gtk.Box, *gtk.Button) {
	titles := vbox(0)
	titles.SetHExpand(true)
	// One line at most; all of it on hover.
	title := label(capital(name), "todo-name")
	title.SetXAlign(0)
	title.SetEllipsize(pango.EllipsizeEnd)
	title.SetTooltipText(capital(name))
	titles.Append(title)
	if note != "" {
		titles.Append(wrapped(note, "todo-quiet"))
	}
	arrow := gtk.NewImageFromIconName("pan-down-symbolic")
	if folded {
		arrow.SetFromIconName("pan-end-symbolic")
	}
	arrow.AddCSSClass("todo-fold")
	arrow.SetVAlign(gtk.AlignStart)
	n := label(fmt.Sprint(count), "todo-quiet", "numeric")
	n.SetVAlign(gtk.AlignStart)
	line := hbox(6)
	line.Append(titles)
	line.Append(arrow)
	line.Append(n)
	b := gtk.NewButton()
	b.SetCSSClasses([]string{"flat", "todo-head"})
	b.SetHExpand(true)
	b.SetChild(line)
	b.ConnectClicked(click)
	top := hbox(0, "todo-top")
	top.Append(b)
	return top, b
}

func (v *todoView) theme(it *todo.Item, items []*todo.Item) *gtk.Box {
	box, name := vbox(0, "todo-theme"), ""
	if it == nil {
		box.AddCSSClass("todo-loose") // no heading: a line, not a heading's gap, sets it apart
	} else {
		var note string
		_, note, _ = strings.Cut(it.Text, " - ")
		name = it.Name()
		links := v.links(note)
		if len(links) > 0 && todo.Key.ReplaceAllString(note, "") == "" {
			note = "" // nothing but its Jira task, which gets a button
		}
		folded := slices.Contains(v.list.State.Collapsed, name) && !v.searching()
		top := v.placeHead(it, name, note, "", folded, it.OpenTasks())
		if len(links) > 0 {
			top.Append(column(links))
		}
		box.Append(top)
		if folded {
			return box
		}
	}
	events := v.list.Events()
	ready := func(it *todo.Item) bool { e, ok := events[it.ID]; return ok && !e.Waiting() && !it.Done }
	items = append(slices.DeleteFunc(slices.Clone(items), func(it *todo.Item) bool { return !ready(it) }),
		slices.DeleteFunc(slices.Clone(items), ready)...) // a task whose event happened: on top
	for _, i := range groupsLast(items) {
		v.rows(box, i, name, 0, false)
	}
	return box
}

// placeHead is the heading of a theme or a group (in the theme in): a click on it folds what is
// under it away (key: what is kept as folded), a double click starts a session for all its tasks.
func (v *todoView) placeHead(it *todo.Item, key, note, in string, folded bool, open int) *gtk.Box {
	top, _ := v.heading(it.Name(), note, folded, open, func() {
		// The double click folds it and opens it again. The button takes the clicks, and the
		// list is drawn anew after each.
		if now := time.Now(); v.headClicked == key && now.Sub(v.headAt) < doubleClick() {
			v.headClicked = ""
			v.later(func() { v.app.startWork(v, it, v.workText(it, in), false); v.render() })
		} else {
			v.headClicked, v.headAt = key, now
		}
		toggleIn(&v.list.State.Collapsed, key)
		v.later(v.list.SaveView)
	})
	if dot := v.sessionDot(it); dot != nil {
		dot.SetVAlign(gtk.AlignCenter)
		top.Append(dot)
	}
	if chip := priorityChip(v.list.Priorities()[it.ID]); chip != nil {
		chip.SetVAlign(gtk.AlignCenter)
		chip.AddCSSClass("todo-prio-head")
		top.Prepend(chip)
	}
	menu := gtk.NewGestureClick() // a right click: its priority
	menu.SetButton(3)
	menu.ConnectPressed(func(_ int, x, y float64) {
		pop, items := gtk.NewPopover(), vbox(0, "split-menu")
		pop.SetHasArrow(false)
		items.Append(label("Priority", "dim-label", "caption-heading", "menu-heading"))
		items.Append(v.priorityRow(it, pop.Popdown))
		pop.SetChild(items)
		pop.SetParent(top)
		at := gdk.NewRectangle(int(x), int(y), 1, 1)
		pop.SetPointingTo(&at)
		pop.ConnectClosed(func() { idle(pop.Unparent) })
		pop.Popup()
	})
	control(top, menu)
	v.dragTask(top, it, in)
	if it.ID != "" && it.ID == v.seek {
		v.seekRow = top
	}
	return top
}

// group is a group of tasks in a theme (or in another group): a small heading, and its tasks
// further in.
func (v *todoView) group(box *gtk.Box, it *todo.Item, theme string, margin int) {
	key := "^" + it.ID
	folded := slices.Contains(v.list.State.Collapsed, key) && !v.searching()
	top := v.placeHead(it, key, "", theme, folded, it.OpenTasks())
	top.AddCSSClass("todo-group")
	top.SetMarginStart(margin)
	box.Append(top)
	if folded {
		return
	}
	name := it.Name()
	if theme != "" {
		name = theme + ": " + name
	}
	for _, c := range groupsLast(it.Children) {
		v.rows(box, c, name, margin+groupIndent, false)
	}
}

// groupsLast puts the groups after the tasks that are in none: a task after a group would look
// like one of its.
func groupsLast(items []*todo.Item) []*todo.Item {
	out := slices.Clone(items)
	slices.SortStableFunc(out, func(a, b *todo.Item) int {
		switch {
		case a.Group() == b.Group():
			return 0
		case a.Group():
			return 1
		}
		return -1
	})
	return out
}

const (
	groupIndent = 14 // what is in a group is this much further in
	stepIndent  = 24 // and a task's steps this much
)

// column puts the links of a row one under the other.
func column(links []gtk.Widgetter) *gtk.Box {
	box := vbox(0)
	box.SetVAlign(gtk.AlignStart)
	for _, l := range links {
		gtk.BaseWidget(l).SetHAlign(gtk.AlignEnd)
		box.Append(l)
	}
	return box
}

// linkRow puts a task's Jira tasks and merge requests side by side, on more lines if need be.
func linkRow(links []gtk.Widgetter) *gtk.FlowBox {
	f := gtk.NewFlowBox()
	f.SetSelectionMode(gtk.SelectionNone)
	f.SetHomogeneous(false)
	f.SetMaxChildrenPerLine(30)
	f.SetColumnSpacing(2)
	f.SetRowSpacing(0)
	f.SetHAlign(gtk.AlignStart)
	f.AddCSSClass("todo-links")
	for _, l := range links {
		f.Append(l)
	}
	return f
}

func tickBox(on bool, tip string, f func()) *gtk.CheckButton {
	b := gtk.NewCheckButton()
	b.SetActive(on)
	b.SetVAlign(gtk.AlignStart)
	b.SetTooltipText(tip)
	b.ConnectToggled(f)
	return b
}

var urlRE = regexp.MustCompile(`https?://[^\s<>"]+[^\s<>".,;:)]`)

func urlMarkup(text string) string {
	out, at := "", 0
	for _, m := range urlRE.FindAllStringIndex(text, -1) {
		u := markdown.Escape(text[m[0]:m[1]])
		out += markdown.Escape(text[at:m[0]]) + `<a href="` + u + `">` + u + "</a>"
		at = m[1]
	}
	return out + markdown.Escape(text[at:])
}

var (
	keyAtEnd = regexp.MustCompile(`\s+[-–—]\s+` + todo.Key.String() + `$`)
	dashes   = regexp.MustCompile(`\s+[-–—](\s+[-–—]\s)`)
	dashEnd  = regexp.MustCompile(`[\s,]+[-–—]?\s*$`)
)

// bare is a task's text without the merge requests and Jira keys that are shown as buttons.
func bare(text string) string {
	if todo.MR.MatchString(text) {
		text = dashes.ReplaceAllString(strings.Join(strings.Fields(todo.MR.ReplaceAllString(text, " ")), " "), "$1")
	}
	for keyAtEnd.MatchString(text) {
		text = keyAtEnd.ReplaceAllString(text, "")
	}
	return dashEnd.ReplaceAllString(text, "")
}

// links are the buttons for a text's Jira tasks and merge requests.
func (v *todoView) links(text string) (out []gtk.Widgetter) {
	seen := map[string]bool{}
	button := func(icon, name, tip, url string) {
		if seen[name] {
			return
		}
		seen[name] = true
		line := hbox(5)
		if icon != "" {
			i := gtk.NewImageFromIconName(icon)
			i.SetPixelSize(11)
			line.Append(i)
		}
		line.Append(label(name))
		b := gtk.NewButton()
		b.SetCSSClasses([]string{"flat", "todo-key"})
		b.SetVAlign(gtk.AlignStart)
		b.SetTooltipText(tip)
		b.SetChild(line)
		b.SetSensitive(url != "")
		b.ConnectClicked(func() { v.openURL(url) })
		out = append(out, b)
	}
	for _, key := range todo.Key.FindAllString(todo.MR.ReplaceAllString(text, " "), -1) {
		if i := v.issue(key); i != nil {
			icon := map[string]string{"new": "ct-task-new", "done": "ct-task-done"}[v.list.Stage(*i)]
			if icon == "" {
				icon = "ct-task-started"
			}
			button(icon, key, i.Summary+"\n"+i.Status.Name+" · open in the browser", i.URL)
		} else if strings.HasSuffix(strings.TrimSpace(todo.MR.ReplaceAllString(text, " ")), key) { // finished, or someone else's
			url := ""
			for _, i := range v.list.Issues {
				if at := strings.LastIndex(i.URL, "/"); at > 0 {
					url = i.URL[:at+1] + key
				}
			}
			button("", key, "Open in the browser", url)
		}
	}
	for _, m := range todo.MR.FindAllStringSubmatch(text, -1) {
		name := m[1] + "!" + m[2]
		mr, icon := v.list.State.MRs[name], ""
		state := map[string]string{"opened": "Open", "merged": "Merged", "closed": "Closed"}[mr.State]
		if state != "" {
			icon = "ct-mr-" + mr.State
		}
		if mr.Draft && mr.State == "opened" {
			state = "Draft"
		}
		button(icon, m[1][strings.LastIndex(m[1], "/")+1:]+" !"+m[2], strings.TrimSpace(mr.Title+"\n"+strings.TrimPrefix(state+" · "+name, " · ")), m[0])
	}
	return out
}

// rows adds a task with its steps, or a group with its tasks. step: it is a step of a task.
func (v *todoView) rows(box *gtk.Box, it *todo.Item, theme string, margin int, step bool) {
	if it.Group() {
		v.group(box, it, theme, margin)
		return
	}
	row := hbox(10, "todo-row")
	row.SetMarginStart(margin)
	if step {
		row.AddCSSClass("todo-sub")
	}
	tip := "Done"
	if it.Done {
		row.AddCSSClass("todo-done")
		tip = "Not done after all"
	}
	row.Append(tickBox(it.Done, tip, func() { v.later(func() { v.list.Toggle(it, theme) }) }))
	text, ready := v.taskText(it)
	if ready {
		row.AddCSSClass("todo-ready")
	}
	row.Append(text)
	folded := v.folded(it)
	if b := v.subsButton(it, folded); b != nil {
		row.Append(b)
	}
	full := it.Text
	if theme != "" {
		full = theme + ": " + it.Text
	}
	startNow := func() {
		v.composing = ""
		v.later(func() { v.app.startWork(v, it, v.workText(it, theme), false); v.render() })
	}
	compose := func() {
		if v.composing == full {
			v.composing = ""
		} else {
			v.composing = full
			v.composer = nil
			v.toComposer = true
		}
		v.redraw()
	}
	if b := v.notNowButton(it); b != nil && !step {
		row.Append(b)
	}
	if dot := v.sessionDot(it); dot != nil {
		dot.SetVAlign(gtk.AlignStart)
		row.Append(dot)
	}
	if b := v.checkButton(it); b != nil {
		row.Append(b)
	}
	// A double click starts a session for it at once, without asking for details.
	twice := gtk.NewGestureClick()
	twice.SetButton(1)
	twice.ConnectPressed(func(n int, _, _ float64) {
		if n == 2 {
			twice.SetState(gtk.EventSequenceClaimed)
			startNow()
		}
	})
	control(row, twice)
	menu := gtk.NewGestureClick()
	menu.SetButton(3)
	menu.ConnectPressed(func(_ int, x, y float64) {
		menu.SetState(gtk.EventSequenceClaimed)
		v.taskMenu(row, x, y, it, theme, compose)
	})
	control(row, menu)
	v.dragTask(row, it, theme)
	if asks := v.asks[it.ID]; v.composing == full || it.ID != "" && len(asks) > 0 {
		// The task and what Claude asks about it, checks for it or starts on it are one
		// frame, the task at its top.
		frame := vbox(0, "todo-framed")
		frame.SetMarginStart(margin)
		row.SetMarginStart(0)
		frame.Append(row)
		if it.ID != "" {
			v.placed[it.ID] = true
		}
		for _, f := range asks {
			frame.Append(f())
		}
		if v.composing == full {
			frame.Append(v.composerBox(it, full, v.brief(it, theme), 0))
		}
		box.Append(frame)
		if v.composing == full && v.toComposer { // just opened: the frame goes to the top of the list
			v.toComposer = false
			after(60, func() bool {
				adj := v.scroll.VAdjustment()
				adj.SetValue(math.Max(0, v.top(frame)-12))
				return false
			})
		}
	} else {
		box.Append(row)
	}
	if it.ID != "" {
		mark := gtk.Widgetter(row)
		if p := row.Parent(); p != nil && gtk.BaseWidget(p).HasCSSClass("todo-framed") {
			mark = p
		}
		v.marks[it.ID] = mark
		if it.ID == v.current {
			gtk.BaseWidget(mark).AddCSSClass("todo-current")
		}
		if it.ID == v.seek {
			v.seekRow = mark
		}
	}
	if folded {
		return
	}
	for _, c := range it.Children {
		v.rows(box, c, full, margin+stepIndent, true)
	}
}

// taskText is the column of a task's row: its title (with its priority), details, who it is
// from, links, what it waits for, and why it is not done. ready: what it waited for happened.
func (v *todoView) taskText(it *todo.Item) (text *gtk.Box, ready bool) {
	title, details := todo.Split(it.Text)
	text = vbox(2)
	text.SetHExpand(true)
	text.SetVAlign(gtk.AlignStart)
	l := wrapped("")
	l.SetMarkup(urlMarkup(capital(bare(title))))
	l.ConnectActivateLink(func(uri string) bool { openLink(uri, l); return true })
	line := hbox(6)
	if chip := priorityChip(v.list.Priorities()[it.ID]); chip != nil {
		chip.SetVAlign(gtk.AlignStart)
		line.Append(chip)
	}
	l.SetHExpand(true)
	line.Append(l)
	if chip := v.kindChip(it); chip != nil {
		line.Append(chip)
	}
	text.Append(line)
	if v.place != "" { // by what's next: where it is
		p := label(strings.ReplaceAll(v.place, ": ", " › "), "todo-more", "todo-place")
		p.SetXAlign(0)
		p.SetEllipsize(pango.EllipsizeEnd)
		text.Append(p)
		v.place = "" // not for its steps
	}
	if details = bare(details); details != "" {
		// Less to see than the title: smaller, dimmer, two lines at most (all of it on hover).
		d := wrapped("", "todo-more")
		d.SetMarkup(urlMarkup(capital(details)))
		d.SetLines(2)
		d.SetEllipsize(pango.EllipsizeEnd)
		d.SetTooltipText(capital(details))
		d.ConnectActivateLink(func(uri string) bool { openLink(uri, d); return true })
		text.Append(d)
	}
	if o := v.list.Origins()[it.ID]; o.Label() != "" {
		f := label("", "todo-more", "todo-origin")
		f.SetEllipsize(pango.EllipsizeEnd)
		f.SetXAlign(0)
		if o.Link != "" { // a click opens where it came from
			f.SetMarkup(`<a href="` + markdown.Escape(o.Link) + `">` + markdown.Escape(o.Label()) + `</a>`)
			f.ConnectActivateLink(func(uri string) bool { openLink(uri, f); return true })
			f.SetTooltipText("Who asked for it, and how: " + o.Link)
		} else {
			f.SetText(o.Label())
			f.SetTooltipText("Who asked for it, and how")
		}
		text.Append(f)
	}
	if links := v.links(it.Text); len(links) > 0 { // under the task, a line of their own
		text.Append(linkRow(links))
	}
	if e, ok := v.list.Events()[it.ID]; ok && !it.Done {
		text.Append(v.eventLine(it, e))
		ready = !e.Waiting()
	}
	if why, at := v.list.NotDoneWhy(it); why != "" {
		n := label("✗ "+why, "todo-more", "todo-not-done")
		n.SetEllipsize(pango.EllipsizeEnd)
		n.SetXAlign(0)
		n.SetTooltipText("Not done (checked " + at.Format("Mon 2 Jan") + "): " + why + "\nClick to check again; else a session checks after a day.")
		click := gtk.NewGestureClick()
		click.ConnectReleased(func(int, float64, float64) {
			if !v.list.Checking(it) { // once, also on a double click
				v.later(func() { v.list.RunCheck(v.list.ResolveNow(it, time.Now())) })
			}
		})
		control(n, click)
		n.SetCursorFromName("pointer")
		text.Append(n)
	}
	return text, ready
}

// folded is whether a task's subtasks are folded away (never while searching).
func (v *todoView) folded(it *todo.Item) bool {
	_, has := v.subs[it.ID]
	return has && slices.Contains(v.list.State.Collapsed, "^"+it.ID) && !v.searching()
}

// subsButton says how many of a task's subtasks are done (also those not shown); a click folds
// them away, or shows them. nil: it has none.
func (v *todoView) subsButton(it *todo.Item, folded bool) *gtk.Button {
	subs, ok := v.subs[it.ID]
	if !ok || it.ID == "" {
		return nil
	}
	icon, tip := "pan-down-symbolic", "Subtasks done; click to hide them"
	if folded {
		icon, tip = "pan-end-symbolic", "Subtasks done; click to show them"
	}
	in := hbox(2)
	in.Append(label(fmt.Sprintf("%d/%d", subs[0], subs[1]), "numeric"))
	in.Append(gtk.NewImageFromIconName(icon))
	b := gtk.NewButton()
	b.SetChild(in)
	b.AddCSSClass("flat")
	b.AddCSSClass("todo-subs")
	b.SetVAlign(gtk.AlignStart)
	b.SetTooltipText(tip)
	b.ConnectClicked(func() {
		toggleIn(&v.list.State.Collapsed, "^"+it.ID)
		v.later(v.list.SaveView)
	})
	return b
}

// toggleIn takes key out of list, or puts it in.
func toggleIn(list *[]string, key string) {
	if i := slices.Index(*list, key); i >= 0 {
		*list = slices.Delete(*list, i, i+1)
	} else {
		*list = append(*list, key)
	}
}

// checkButton is for a task with a Jira task or an MR: a hidden session checks whether it is
// done. Other tasks have none (the menu starts a session for any). While it checks, a spinner;
// when it found the task not done, a button that checks again. nil: it can't be checked.
func (v *todoView) checkButton(it *todo.Item) gtk.Widgetter {
	if !todo.CanResolve(it) {
		return nil
	}
	check := func() { v.later(func() { v.list.RunCheck(v.list.ResolveNow(it, time.Now())) }) }
	why, _ := v.list.NotDoneWhy(it)
	switch {
	case v.list.Checking(it):
		s := gtk.NewSpinner()
		s.Start()
		s.SetTooltipText("Checking whether this is done…")
		s.AddCSSClass("todo-checking")
		s.SetVAlign(gtk.AlignStart)
		return s
	case why != "":
		b := iconButton("emblem-important-symbolic", "Not done: "+why+"\nClick to check again (a double click on the task starts a session for it)", check)
		b.AddCSSClass("todo-go")
		b.AddCSSClass("todo-not-done-go")
		b.SetVAlign(gtk.AlignStart)
		return b
	}
	b := iconButton("media-playback-start-symbolic", "Check whether this is done: deployed, working and done in Jira (in the background)", check)
	b.AddCSSClass("todo-go")
	b.SetVAlign(gtk.AlignStart)
	return b
}

// idOf is " ^k3f9", the item's ID as the Terminus MCP's tools know it; "" if it has none.
func idOf(it *todo.Item) string {
	if it.ID == "" {
		return ""
	}
	return " ^" + it.ID
}

// closedBox is what was finished in the last days; its tick puts a thing back on the list.
func (v *todoView) closedBox(entries []todo.Entry) *gtk.Box {
	box := vbox(0, "todo-theme", "todo-closed")
	top, _ := v.heading("Closed in the last 7 days", "", !v.openClosed, len(entries), func() {
		v.openClosed = !v.openClosed
		v.redraw()
	})
	box.Append(top)
	if !v.openClosed && !v.searching() {
		return box
	}
	for _, e := range entries {
		row := hbox(10, "todo-row")
		row.Append(tickBox(true, "Put it back on the list", func() { v.later(func() { v.list.Reopen(e) }) }))
		l := wrapped("")
		theme := ""
		if e.Theme != "" {
			theme = `<span alpha="65%">` + markdown.Escape(capital(e.Theme)) + " · </span>"
		}
		how := ""
		if e.How != "" {
			how = `<span alpha="65%"> · ` + markdown.Escape(e.How) + "</span>"
		}
		l.SetMarkup(theme + urlMarkup(bare(e.Text)) + how)
		l.ConnectActivateLink(func(uri string) bool { openLink(uri, l); return true })
		l.SetHExpand(true)
		l.SetVAlign(gtk.AlignStart)
		row.Append(l)
		if links := v.links(e.Text); len(links) > 0 {
			row.Append(column(links))
		}
		day := label(e.Time().Format("Mon"), "todo-quiet")
		day.SetVAlign(gtk.AlignStart)
		day.SetTooltipText(e.Time().Format("Monday, 2 January"))
		row.Append(day)
		box.Append(row)
	}
	return box
}

// --- questions -------------------------------------------------------------------------

func (v *todoView) question(q todo.Question, framed bool) *gtk.Box {
	box, top, texts := vbox(8, "todo-ask"), hbox(8), vbox(2)
	texts.SetHExpand(true)
	if q.About != "" && !framed { // in its task's frame the task says it
		texts.Append(wrapped(q.About, "todo-about"))
	}
	texts.Append(wrapped(q.Text))
	top.Append(texts)
	settle := func(how, said string) {
		delete(v.drafts, q.ID)
		v.later(func() { v.list.Settle(q, how, said) })
	}
	dismiss := iconButton("window-close-symbolic", "Dismiss: don't ask again", func() { settle("dismissed", "") })
	dismiss.AddCSSClass("todo-close")
	dismiss.SetVAlign(gtk.AlignStart)
	top.Append(dismiss)
	box.Append(top)
	buttons := adw.NewWrapBox()
	buttons.SetChildSpacing(6)
	buttons.SetLineSpacing(6)
	box.Append(buttons)
	if q.Kind == "run" {
		told := q.Told()
		b := gtk.NewButtonWithLabel(q.Label)
		b.SetCSSClasses([]string{"pill", "todo-run"})
		b.SetTooltipText("A session looks into it in the background, in the mode new tabs start in. It is told to only look and report")
		b.ConnectClicked(func() {
			delete(v.drafts, q.ID)
			v.later(func() { v.list.RunCheck(q) })
		})
		buttons.Append(b)
		// All of it, so that the user knows what they approve.
		l := wrapped(told, "todo-quiet")
		l.SetSelectable(true)
		l.SetMarginStart(18)
		l.SetMarginTop(6)
		box.Append(fold("What it will be told", l))
		return box
	}
	for _, o := range q.Options {
		l := gtk.NewLabel(o)
		l.SetWrap(true)
		l.SetNaturalWrapMode(gtk.NaturalWrapNone)
		b := gtk.NewButton()
		b.SetCSSClasses([]string{"pill", "todo-option"})
		b.SetChild(l)
		b.ConnectClicked(func() { settle("answered", o) })
		buttons.Append(b)
	}
	e := v.draft(q.ID, "Something else…", "todo-other", func(text string) {
		if text != "" {
			settle("answered", text)
		}
	})
	e.SetWidthChars(16)
	buttons.Append(e)
	return box
}

// sessionDot shows that the session of a task (or a theme) is open: whether Claude works on it
// or waits for you. A click goes there. nil without one.
func (v *todoView) sessionDot(it *todo.Item) *gtk.Button {
	c := v.app.session(v.list.SessionOf(it.ID))
	if c == nil {
		return nil
	}
	b := iconButton("media-record-symbolic", "", func() { v.app.focus(c) })
	b.AddCSSClass("todo-session")
	showDot(b, c.taskState())
	v.dots[c.S.ID] = append(v.dots[c.S.ID], b)
	return b
}

var dotTips = map[string]string{"working": "A session is working on it", "waiting": "Its session waits for you", "open": "Its session is open"}

func showDot(b *gtk.Button, state string) {
	for st, tip := range dotTips {
		if st == state {
			b.AddCSSClass("todo-session-" + st)
			b.SetTooltipText(tip + "\nClick to go there")
		} else {
			b.RemoveCSSClass("todo-session-" + st)
		}
	}
}

// showState shows on its task what a session does now. (Without drawing the list again: that
// takes a good part of a second with many tasks, and this comes with each prompt.)
func (v *todoView) showState(c *Conversation) {
	for _, b := range v.dots[c.S.ID] {
		showDot(b, c.taskState())
	}
}

// eventLine says what a task waits for, or that it happened (with a button to say it was seen).
func (v *todoView) eventLine(it *todo.Item, e todo.Event) *gtk.Box {
	line := hbox(4)
	var text, tip string
	switch {
	case !e.Waiting() && !e.ToCheck() && e.At.IsZero():
		text = "✓ " + e.Label()
		tip = "The task it waited for is done. ✕ when you have seen it."
	case !e.Waiting() && !e.ToCheck():
		text = "⏰ " + e.Label()
		tip = "The time it waited for came. ✕ when you have seen it."
	case !e.Waiting():
		text = "✓ " + e.Label()
		tip = "Happened (found " + e.Happened.Format("Mon 15:04") + ")"
		if e.Note != "" {
			tip += ": " + e.Note
		}
		tip += "\n✕ when you have seen it."
	case e.Email != "":
		text = "✉ " + e.Label()
		tip = "Waits for a reply: a session looks in your email every half hour (the task's menu looks now)."
		switch {
		case v.list.CheckingEvent(it):
			text += " · checking…"
		case !e.Checked.IsZero():
			tip += "\nChecked " + e.Checked.Format("Mon 15:04")
			if e.Note != "" {
				tip += ": " + e.Note
			}
		}
	case e.What != "":
		text = "🚀 " + e.Label()
		tip = "Waits for it: a session checks every half hour (the task's menu checks now)."
		switch {
		case v.list.CheckingEvent(it):
			text += " · checking…"
		case !e.Checked.IsZero():
			tip += "\nChecked " + e.Checked.Format("Mon 15:04")
			if e.Note != "" {
				tip += ": " + e.Note
			}
		}
	case e.At.IsZero():
		text = "⏳ " + e.Label()
		tip = "Waits for that task: you are told when it is ticked."
	default:
		text = "⏰ " + e.Label()
		tip = "Waits for this time: you are told when it comes."
	}
	l := label(text, "todo-more", "todo-event")
	l.SetEllipsize(pango.EllipsizeEnd)
	l.SetXAlign(0)
	l.SetTooltipText(tip)
	l.SetHExpand(true)
	line.Append(l)
	if !e.Waiting() {
		l.AddCSSClass("todo-event-happened")
		b := iconButton("window-close-symbolic", "Seen: the task no longer shows it", func() { v.later(func() { v.list.ClearEvent(it.ID) }) })
		b.AddCSSClass("todo-go")
		b.SetVAlign(gtk.AlignStart)
		line.Append(b)
	}
	return line
}

// priorityChip is a small coloured "P2" for an item's priority; nil for none.
func priorityChip(p int) *gtk.Label {
	if p < 1 || p > 5 {
		return nil
	}
	l := label(fmt.Sprintf("P%d", p), "todo-prio", fmt.Sprintf("todo-p%d", p))
	l.SetTooltipText(fmt.Sprintf("Priority %d of 5 (P1 is the most urgent)", p))
	return l
}
