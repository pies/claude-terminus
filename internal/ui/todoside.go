package ui

// To Do and New are tool windows (tools.go): To Do at the left's top, New under it, unless the
// user put them elsewhere. Their icons in the edge bar (and Ctrl+Shift+K, win.todo, for To Do)
// show them and hide them. Hidden, the list keeps being updated, as an open tab was.

const todoWidth = 440 // what a side starts with

// newToolWindows makes the window's tool windows.
func (w *Window) newToolWindows() {
	t := w.tools
	list := t.add("todo", "To Do", "checkbox-checked-symbolic", toolPlace{Side: "left"})
	name := label("To Do", "heading", "tool-title") // in the list's bar, to be ordered with its buttons
	w.todoName = name
	list.parts = func() []toolPart {
		if w.todo == nil {
			return nil
		}
		return append([]toolPart{{"name", "Name", name}}, w.todo.headParts()...)
	}
	list.available = func() bool { return w.todoList() != nil }
	list.prepare = w.ensureTodo
	feed := t.add("feed", "New: what is new in your mail, chat and Jira", "preferences-system-notifications-symbolic", toolPlace{Side: "left", Second: true})
	feed.available = list.available
	feed.parts = func() []toolPart {
		if w.todo == nil {
			return nil
		}
		return w.todo.feed.headParts()
	}
	feed.prepare = w.ensureTodo
	agent := t.add("agent", "Agent", "system-users-symbolic", toolPlace{Side: "right"})
	agent.available = func() bool { return w.agent != nil }
	agent.prepare = w.resumeAgent
	agent.hidden = w.pauseAgent
	w.runs = newRunningView(w, t.add("running", "Running: the Claude sessions that run now", "system-run-symbolic", toolPlace{Side: "right", Second: true}))
	w.todoBtn, w.feedBtn = list.btn, feed.btn
	w.todoBtn.SetTooltipText(w.app.withKey("To Do", "win.todo"))
	t.update()
}

// toggleTodo shows the list, or hides it.
func (w *Window) toggleTodo() {
	if w.tools.isShown("todo") {
		w.hideTodo()
		return
	}
	w.showTodo(true)
}

// openTodo shows the list, and goes to it.
func (w *Window) openTodo() { w.showTodo(true) }

func (w *Window) showTodo(focus bool) {
	w.tools.show("todo")
	w.todoBtn.RemoveCSSClass("todo-attention")
	if focus && w.todo != nil && w.tools.isShown("todo") {
		w.todo.Focus()
	}
}

func (w *Window) hideTodo() { w.tools.hide("todo") }

// ensureTodo makes the view of the window's list, if it has none or another's; false: there is no list.
func (w *Window) ensureTodo() bool {
	if w.todo == nil || w.todo.list != w.todoList() {
		if w.todoList() == nil {
			w.noTodoFile()
			return false
		}
		w.setTodo(w.newTodoView())
	}
	return w.todo != nil
}

// refreshTodo shows the list of the window's project, after it changed.
func (w *Window) refreshTodo() {
	if w.todo == nil || w.todo.list == w.todoList() {
		w.tools.update()
		return
	}
	shown := w.tools.isShown("todo") || w.tools.isShown("feed")
	w.setTodo(nil)
	if shown && !w.ensureTodo() {
		w.tools.hide("todo")
		w.tools.hide("feed")
	}
	w.tools.update()
}

// setTodo puts a list's view in To Do and its feed in New, in place of the ones there; nil leaves them empty.
func (w *Window) setTodo(v *todoView) {
	list, feed := w.tools.byID["todo"], w.tools.byID["feed"]
	if old := w.todo; old != nil {
		list.body.Remove(old)
		old.bar.Remove(w.todoName)
		list.head.Remove(old.bar)
		feed.head.Remove(old.feed.head)
		feed.body.Remove(old.feed)
		old.win = nil
	}
	w.todo = v
	if v != nil {
		v.win = w
		v.SetVExpand(true)
		list.body.Append(v)
		v.bar.Prepend(w.todoName)
		list.head.Append(v.bar)
		feed.head.Append(v.feed.head)
		v.feed.SetVExpand(true)
		feed.body.Append(v.feed)
		w.tools.showParts(list)
		w.tools.showParts(feed)
	}
}

// todoSeen: the list is in sight, in the window in use.
func (w *Window) todoSeen() bool { return w.IsActive() && w.tools.isShown("todo") }

// toolsFrom are the tool windows' places from a state kept before there were tool windows.
func toolsFrom(st windowState) *toolsState {
	side := "left"
	agent := toolPlace{Side: "right"}
	if st.TodoRight {
		side, agent = "right", toolPlace{Side: "left"}
	}
	t := &toolsState{Places: map[string]toolPlace{"todo": {Side: side}, "feed": {Side: side, Second: true}, "agent": agent,
		"running": {Side: agent.Side, Second: true}},
		Sizes: map[string]int{}}
	if st.TodoWidth > 0 {
		t.Sizes[side] = st.TodoWidth
	}
	if st.FeedHeight > 0 {
		t.Sizes[side+".split"] = st.FeedHeight
	}
	if st.TodoOpen {
		t.Shown = append(t.Shown, "todo")
	}
	if st.FeedAlone || st.TodoOpen && !st.FeedHidden {
		t.Shown = append(t.Shown, "feed")
	}
	return t
}
