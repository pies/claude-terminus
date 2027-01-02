package ui

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"terminus/internal/claude"
	"terminus/internal/server"
)

// command is a / command that the app runs: Claude Code has it only in its terminal view, or
// the app shows something for it.
type command struct {
	claude.Command
	aliases string
	run     func(c *Conversation, arg string)
}

var commands []command

func init() { // (not in the declaration: /help lists them)
	add := func(name, hint, what string, run func(c *Conversation, arg string), aliases ...string) {
		commands = append(commands, command{claude.Command{Name: name, ArgumentHint: hint, Description: what}, " " + strings.Join(aliases, " ") + " ", run})
	}
	add("add-dir", "<path>", "Let the session use another folder too", (*Conversation).addDir)
	add("background", "[prompt]", "Go on in the background, where you can go on writing meanwhile", func(c *Conversation, arg string) {
		c.S.ToBackground()
		if arg != "" {
			c.send(arg)
		}
	}, "bg")
	add("branch", "[name]", "Go on from here in another tab too", func(c *Conversation, arg string) {
		c.branch(cmp.Or(arg, c.Label()+" (branch)"), "")
	})
	add("btw", "[question]", "Ask something on the side, or open a side session, without interrupting this one", (*Conversation).aside)
	add("cd", "<path>", "Go on in another folder", (*Conversation).changeDir)
	add("color", "[name|#rrggbb|default|random]", "The color of this session's prompt, from a grid without a name", (*Conversation).setColor)
	add("copy", "[n]", "Copy the last answer, or the n-th last", (*Conversation).copyAnswer)
	add("diff", "", "Show the changes that are not committed yet", (*Conversation).showDiff)
	add("exit", "", "Close this tab", func(c *Conversation, _ string) { c.pane.view.ClosePage(c.pane.view.Page(c)) }, "quit")
	add("export", "[file]", "Save the conversation as a text", (*Conversation).export)
	add("fork", "<prompt>", "Let a copy of this conversation work on something, in another tab", func(c *Conversation, arg string) {
		if arg == "" {
			c.hint("What should it do? /fork <prompt>", 3000)
			return
		}
		c.branch(firstWords(arg), arg)
	})
	add("help", "", "List the commands", func(c *Conversation, _ string) { c.listCommands() }, "commands")
	add("login", "", "Log in to Claude, or with another login", func(c *Conversation, _ string) { c.logIn() })
	add("mcp", "", "The MCP servers: log in, connect again, turn on or off", (*Conversation).mcp)
	add("memory", "", "Open the instructions and memories that the session reads", (*Conversation).memory)
	add("model", "[name]", "Switch the model", (*Conversation).chooseModel)
	add("effort", "[level]", "How much it thinks", func(c *Conversation, arg string) {
		if slices.Contains([]string{"low", "medium", "high", "xhigh", "max"}, arg) {
			c.effort = arg // also after a restart
		} else if arg == "auto" {
			c.effort = ""
		}
		c.send(strings.TrimSpace("/effort " + arg))
	})
	add("plan", "[what]", "Plan mode, or the plan if it is on", (*Conversation).plan)
	add("rename", "[name]", "Give this session a name", func(c *Conversation, arg string) {
		if arg != "" {
			c.S.Rename(arg)
		} else {
			c.pane.win.rename(c)
		}
	}, "name")
	add("restart", "", "Start Claude Code again, with the same conversation", func(c *Conversation, _ string) {
		if !c.runs {
			c.start()
			return
		}
		c.whenIdle("Claude Code starts again")
	})
	add("resume", "", "Open an earlier session", func(c *Conversation, _ string) { c.pane.win.launchTab() }, "continue")
	add("rewind", "", "Go back to an earlier prompt, with the files or without (Esc Esc)", func(c *Conversation, _ string) { c.rewind() }, "checkpoint", "undo")
	add("skills", "", "List the skills", (*Conversation).skills)
	add("status", "", "Version, account, model and setup", (*Conversation).showStatus)
	add("subtask", "<task>", "Give a task to a subagent that knows this conversation", func(c *Conversation, arg string) {
		if arg == "" {
			c.hint("What should it do? /subtask <task>", 3000)
			return
		}
		c.send("Give this to a subagent (one with this conversation's context if you can, else tell it all that it needs), and tell me what comes of it: " + arg)
	})
	add("tasks", "", "What runs in the background", (*Conversation).tasks, "bashes")
	add("version", "", "Show the versions", func(c *Conversation, _ string) {
		c.ask("/version", "get_binary_version", nil, func(data json.RawMessage) string {
			var v struct{ Version string }
			json.Unmarshal(data, &v)
			return "Claude Code " + v.Version + ", " + versions()
		})
	})

	// Screens of Claude Code's own, which open in a terminal.
	for _, s := range [][3]string{
		{"artifacts", "", "Browse your artifacts"},
		{"feedback", "share bug", "Send feedback about Claude Code"},
		{"hooks", "", "View the hooks"},
		{"ide", "", "Manage the connection to an editor"},
		{"install-github-app", "", "Set up Claude for a repository's GitHub Actions"},
		{"install-slack-app", "", "Install the Claude app for Slack"},
		{"keybindings", "", "Open Claude Code's keyboard shortcuts file"},
		{"logout", "", "Log this account out"},
		{"mobile", "ios android", "Get the Claude app for a phone"},
		{"passes", "", "Share Claude Code with friends"},
		{"permissions", "allowed-tools", "What the session may do without asking"},
		{"plugin", "plugins marketplace", "Manage the plugins"},
		{"privacy-settings", "", "View and change your privacy settings"},
		{"release-notes", "", "What is new in Claude Code"},
		{"remote-env", "", "The environment for agents in the cloud"},
		{"setup-bedrock", "", "Set up Amazon Bedrock"},
		{"setup-vertex", "", "Set up Google Vertex AI"},
		{"teleport", "tp", "Go on with a session from the cloud"},
		{"upgrade", "", "Change your plan"},
		{"web-setup", "", "Set up sessions in the cloud"},
		{"workflows", "", "Browse the workflows"},
	} {
		add(s[0], "", s[2]+" (in a terminal)", func(c *Conversation, arg string) { c.inTerminal(strings.TrimSpace("/"+s[0]+" "+arg), "") }, strings.Fields(s[1])...)
	}
	// These are about the session: it goes on there.
	for _, s := range [][3]string{
		{"desktop", "app", "Go on with this session in Claude Desktop"},
		{"remote-control", "rc", "Go on with this session from claude.ai or a phone"},
	} {
		add(s[0], "", s[2]+" (in a terminal)", func(c *Conversation, _ string) { c.moveToTerminal("/" + s[0]) }, strings.Fields(s[1])...)
	}
	// And these are about the terminal.
	for _, s := range [][2]string{
		{"scroll-speed", "The mouse wheel works as in all apps."},
		{"statusline", "The line below the prompt is the app's own."},
		{"terminal-setup", "Shift+Enter works here without it."},
		{"theme", "The app is light or dark as GNOME is. The font is in Preferences."},
		{"tui", "It changes how Claude Code draws in a terminal."},
		{"voice", "The app cannot take dictation."},
	} {
		commands = append(commands, command{claude.Command{Name: s[0]}, "", func(c *Conversation, _ string) { c.reply("/"+s[0], s[1]) }})
	}
	slices.SortStableFunc(commands, func(a, b command) int { return cmp.Compare(a.Name, b.Name) })
}

// ownCommand runs a command that is the app's.
func (c *Conversation) ownCommand(text string) bool {
	name, arg, _ := strings.Cut(text, " ")
	name, slash := strings.CutPrefix(name, "/")
	if !slash || name == "" || c.pane == nil {
		return false
	}
	for _, k := range commands {
		if k.Name == name || strings.Contains(k.aliases, " "+name+" ") {
			c.remember(text)
			c.setPrompt("", true)
			c.histI = -1
			c.showPosition()
			k.run(c, strings.TrimSpace(arg))
			return true
		}
	}
	return false
}

// allCommands are Claude Code's and the app's. Those without a description are not listed.
func (c *Conversation) allCommands() []claude.Command {
	own := map[string]bool{}
	var out []claude.Command
	for _, k := range commands {
		own[k.Name] = true
		if k.Description != "" {
			out = append(out, k.Command)
		}
	}
	for _, k := range c.S.Commands {
		if !own[k.Name] {
			out = append(out, k)
		}
	}
	return out
}

// --- answers in the conversation ---------------------------------------------------------

// reply shows a command and what the app says to it. Claude doesn't see it.
func (c *Conversation) reply(command, text string) *textRow {
	c.stick = true
	c.addPrompt(command, nil)
	r := newTextRow(text, c.filesFrom(), "")
	c.add(r)
	return r
}

// ask shows what Claude Code answers to a request.
func (c *Conversation) ask(command, request string, fields map[string]any, text func(json.RawMessage) string) {
	c.query(request, fields, func(data json.RawMessage) { c.reply(command, text(data)) })
}

func (c *Conversation) query(request string, fields map[string]any, f func(json.RawMessage)) {
	c.S.Query(request, fields, func(data json.RawMessage, err error) {
		switch {
		case c.closed || c.pane == nil:
		case err != nil:
			c.Note("Claude Code: "+err.Error(), true)
		default:
			f(data)
		}
	})
}

func (c *Conversation) showStatus(string) {
	c.ask("/status", "get_status", nil, func(data json.RawMessage) string {
		var st struct {
			Sections []struct {
				Title string
				Rows  []struct {
					Label string
					Value any
				}
			}
		}
		json.Unmarshal(data, &st)
		var b strings.Builder
		if c.computer != nil {
			fmt.Fprintf(&b, "**Computer:** %s  \n", c.computer.Name)
		} else {
			fmt.Fprintf(&b, "**Account:** %s  \n", claude.AccountLabel(c.Account))
		}
		for _, s := range st.Sections {
			for _, r := range s.Rows {
				if v := strings.TrimSpace(fmt.Sprint(r.Value)); r.Value != nil && v != "" {
					fmt.Fprintf(&b, "**%s:** %s  \n", cmp.Or(r.Label, s.Title), v)
				}
			}
		}
		return b.String()
	})
}

func (c *Conversation) aside(question string) {
	if question == "" {
		c.openSide("", "")
		return
	}
	if c.S.Out == nil {
		c.hint("The session is not running", 2000)
		return
	}
	r := c.reply("/btw "+question, "…")
	c.S.Query("side_question", map[string]any{"question": question}, func(data json.RawMessage, err error) {
		var a struct{ Response string }
		json.Unmarshal(data, &a)
		switch {
		case c.closed:
		case err != nil:
			r.setText("No answer: " + err.Error())
		default:
			r.setText(cmp.Or(a.Response, "No answer."))
			if a.Response != "" {
				c.offerSide(question, a.Response)
			}
		}
	})
}

func (c *Conversation) showDiff(string) {
	c.query("get_workspace_diff", nil, func(data json.RawMessage) {
		var d struct {
			Diff *struct {
				Stats        struct{ FilesCount, LinesAdded, LinesRemoved int }
				PerFileStats []struct {
					Path                  string
					IsBinary, IsUntracked bool
				}
				Hunks []claude.Change
			}
			Reason string `json:"noDiffReason"`
		}
		json.Unmarshal(data, &d)
		if d.Diff == nil || len(d.Diff.PerFileStats) == 0 {
			text := "Nothing has changed since the last commit."
			if d.Reason == "no-repository" {
				text = "This folder is not in a git repository."
			}
			c.reply("/diff", text)
			return
		}
		s := d.Diff.Stats
		text := fmt.Sprintf("%d files, +%d −%d", s.FilesCount, s.LinesAdded, s.LinesRemoved)
		if s.FilesCount == 1 {
			text = fmt.Sprintf("%s, +%d −%d", d.Diff.PerFileStats[0].Path, s.LinesAdded, s.LinesRemoved)
		}
		for _, f := range d.Diff.PerFileStats {
			if f.IsUntracked {
				text += "\n- new: " + f.Path
			} else if f.IsBinary {
				text += "\n- binary: " + f.Path
			}
		}
		r := c.reply("/diff", text)
		if len(d.Diff.Hunks) > 0 {
			r.box.Append(diffView(d.Diff.Hunks, c.S.Cwd))
		}
	})
}

func (c *Conversation) plan(arg string) {
	if c.S.Mode == "plan" && (arg == "" || arg == "open") {
		c.ask("/plan", "get_plan", nil, func(data json.RawMessage) string {
			var p struct{ Content, Plan, Path, FilePath string }
			json.Unmarshal(data, &p)
			return cmp.Or(p.Content, p.Plan, p.Path, p.FilePath, "Plan mode is on. There is no plan yet.")
		})
		return
	}
	c.S.SetMode("plan")
	if arg != "" && arg != "open" {
		c.send(arg)
	}
}

// --- this session --------------------------------------------------------------------------

func (c *Conversation) chooseModel(arg string) {
	if arg == "" {
		c.bar.modelBtn.Popup()
		return
	}
	for _, m := range c.S.Models {
		if strings.EqualFold(m.Value, arg) || strings.EqualFold(m.DisplayName, arg) {
			c.S.SetModel(m)
			c.bar.chosen(m.Value)
			c.hint(m.DisplayName, 2000)
			return
		}
	}
	c.send("/model " + arg)
}

// path is a folder as typed: "~/x", "../x" or with quotes.
func (c *Conversation) path(arg string) string {
	if c.computer != nil {
		arg = c.computer.fullPath(strings.Trim(arg, `"'`))
	}
	return pathFrom(c.S.Cwd, arg)
}

func pathFrom(folder, arg string) string {
	arg = strings.Trim(arg, `"'`)
	if arg == "~" || strings.HasPrefix(arg, "~/") {
		arg = claude.Home + arg[1:]
	}
	if !filepath.IsAbs(arg) {
		arg = filepath.Join(folder, arg)
	}
	return filepath.Clean(arg)
}

func (c *Conversation) changeDir(arg string) {
	if arg == "" {
		c.pane.win.moveSession(c)
		return
	}
	switch dir := c.path(arg); {
	case c.computer == nil && !claude.IsDir(dir):
		c.hint("There is no folder "+claude.ShortPath(dir), 3000)
	case c.Working():
		c.hint("The session is still working", 2000)
	default:
		c.moveTo(dir)
	}
}

func (c *Conversation) addDir(arg string) {
	if arg == "" && c.computer != nil {
		c.hint("Which one? /add-dir <path>", 3000)
		return
	}
	if arg == "" {
		c.pane.win.pickFolder("A Folder for the Session to Use", c.S.Cwd, c.addDir)
		return
	}
	dir := c.path(arg)
	if c.computer == nil && !claude.IsDir(dir) {
		c.hint("There is no folder "+claude.ShortPath(dir), 3000)
		return
	}
	if !slices.Contains(c.dirs, dir) {
		c.dirs = append(c.dirs, dir)
	}
	c.whenIdle("The session can use " + claude.ShortPath(dir) + " too")
}

// whenIdle starts Claude Code again, once it is idle.
func (c *Conversation) whenIdle(what string) {
	if c.Working() {
		what += ", once it is done"
	}
	c.Note(what, false)
	c.stale = true
	c.renew()
	c.Changed()
}

func firstWords(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if r := []rune(text); len(r) > 50 {
		return string(r[:50]) + "…"
	}
	return text
}

// goOn opens a copy of the conversation in a tab: all of it, or until the message at.
func (c *Conversation) goOn(at, title string) *Conversation {
	n := NewConversation(newID(), c.S.Cwd, c.Account, c.model, false)
	if c.computer != nil {
		n.elsewhere(c.computer)
	}
	n.fork, n.at = c.S.ID, at
	if c.onlyCopy() {
		n.fork, n.at = c.fork, cmp.Or(at, c.at)
	}
	n.S.Title, n.S.Mode, n.S.Color, n.icon = title, c.S.Mode, c.S.Color, c.icon
	n.autoIcon, n.noIcon = c.autoIcon, c.noIcon // an automatic one is chosen anew for the copy
	n.effort, n.dirs = c.effort, slices.Clone(c.dirs)
	n.showColor()
	n.bar.update()
	return n
}

// onlyCopy is whether it is a copy in which nothing was said yet: it has no transcript of its own.
func (c *Conversation) onlyCopy() bool { return c.computer == nil && c.fork != "" && !c.Resumable() }

func (c *Conversation) branch(title, prompt string) {
	if len(c.prompts) == 0 && !c.Resumable() && !c.onlyCopy() {
		c.hint("There is no conversation yet", 2000)
		return
	}
	n := c.goOn("", title)
	n.first = prompt
	n.setPrompt(prompt, true)
	c.pane.win.activate(c.pane)
	c.pane.win.inTab(n)
}

// rewind goes back to a prompt: a new session takes this one's place, which is kept.
func (c *Conversation) rewind() {
	if c.Working() {
		c.hint("The session is still working", 2000)
		return
	}
	if c.computer == nil {
		c.rewindAmong(claude.Points(c.S.ID))
		return
	}
	c.far.call(server.Call{Do: "points"}, func(r *server.Reply) {
		var points []claude.Point
		for _, p := range r.Points {
			points = append(points, claude.Point{ID: p.ID, Before: p.Before, Text: p.Text, Time: p.Time})
		}
		if c.pane != nil {
			c.rewindAmong(points)
		}
	})
}

func (c *Conversation) rewindAmong(points []claude.Point) {
	if len(points) == 0 {
		c.hint("There is nothing to go back to", 2000)
		return
	}
	d := newListDialog("Go Back to a Prompt", "Search", 640, 520)
	fill := func() {
		d.clear()
		words := strings.Fields(strings.ToLower(d.search.Text()))
		for _, p := range slices.Backward(points) {
			low := strings.ToLower(p.Text)
			if slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(low, w) }) {
				continue
			}
			d.add(twoLabels(firstLineOf(p.Text), p.Time.Local().Format("15:04")), func() { c.rewindTo(p) })
		}
		d.selectFirst()
	}
	d.onSearch(fill)
	d.ConnectClosed(c.Focus)
	d.Present(c)
}

func (c *Conversation) rewindTo(p claude.Point) {
	c.S.Query("rewind_files", map[string]any{"user_message_id": p.ID, "dry_run": true}, func(data json.RawMessage, err error) {
		if c.closed || c.pane == nil {
			return
		}
		var r struct {
			CanRewind             bool
			FilesChanged          []string
			Insertions, Deletions int
		}
		json.Unmarshal(data, &r)
		files := err == nil && r.CanRewind && len(r.FilesChanged) > 0
		text := "The conversation goes on from before “" + firstWords(p.Text) + "”. This one stays in the list of earlier sessions."
		if files {
			names := r.FilesChanged[:min(6, len(r.FilesChanged))]
			for i, f := range names {
				names[i] = claude.Short(f, c.S.Cwd)
			}
			text += fmt.Sprintf("\n\nClaude's edits since then: %s", strings.Join(names, ", "))
			if n := len(r.FilesChanged) - len(names); n > 0 {
				text += fmt.Sprintf(" and %d more", n)
			}
			text += ". What commands changed cannot be taken back."
		}
		d := adw.NewAlertDialog("Go Back?", text)
		d.AddResponse("cancel", "Cancel")
		if files {
			d.AddResponse("files", "Files Only")
			d.AddResponse("both", "Conversation and Files")
			d.SetResponseAppearance("both", adw.ResponseDestructive)
			d.SetResponseAppearance("files", adw.ResponseDestructive)
		}
		d.AddResponse("talk", "Conversation")
		d.SetDefaultResponse("talk")
		d.SetCloseResponse("cancel")
		d.ConnectResponse(func(answer string) {
			if c.closed || c.pane == nil {
				return
			}
			switch answer {
			case "talk":
				idle(func() { c.goBack(p) })
			case "files", "both":
				c.S.Query("rewind_files", map[string]any{"user_message_id": p.ID}, func(data json.RawMessage, err error) {
					var r struct {
						CanRewind bool
						Error     string
					}
					json.Unmarshal(data, &r)
					if err == nil && !r.CanRewind {
						err = errors.New(cmp.Or(r.Error, "not possible"))
					}
					switch {
					case c.closed || c.pane == nil:
					case err != nil:
						c.Note("The files were not changed back: "+err.Error(), true)
					case answer == "both":
						c.goBack(p)
					default:
						c.Note("The files are as they were before “"+firstWords(p.Text)+"”", false)
					}
				})
			default:
				c.Focus()
			}
		})
		d.Present(c)
	})
}

func (c *Conversation) goBack(p claude.Point) {
	if c.closed || c.pane == nil || c.Working() {
		return
	}
	n := c.goOn(p.Before, c.S.Title)
	if p.Before == "" { // there was nothing before it
		n.fork = ""
	}
	n.setPrompt(p.Text, true)
	in := c.pane
	old := in.view.Page(c)
	n.setGroup(c.inGroup())
	made := in.add(n, false)
	in.view.ReorderPage(made, in.view.PagePosition(old)+1)
	in.view.SetSelectedPage(made)
	in.view.ClosePage(old)
}

// --- files ---------------------------------------------------------------------------------

func (c *Conversation) copyAnswer(arg string) {
	n := 1
	if arg != "" {
		if n, _ = strconv.Atoi(arg); n < 1 {
			c.hint("/copy 2 copies the last answer but one", 3000)
			return
		}
	}
	if n > len(c.answers) {
		c.hint("There is no such answer", 2000)
		return
	}
	copyText(c, c.answers[len(c.answers)-n].text)
}

func (c *Conversation) export(arg string) {
	c.query("export_conversation", nil, func(data json.RawMessage) {
		var e struct {
			Text string
			Name string `json:"default_filename"`
		}
		json.Unmarshal(data, &e)
		if strings.TrimSpace(e.Text) == "" {
			c.hint("There is no conversation yet", 2000)
			return
		}
		save := func(path string, flags int) {
			f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|flags, 0o600)
			if err == nil {
				_, err = f.WriteString(e.Text)
				err = errors.Join(err, f.Close())
			}
			if err != nil {
				c.Note("Not saved: "+err.Error(), true)
				return
			}
			c.reply(strings.TrimSpace("/export "+arg), "Saved as "+path)
		}
		folder := c.S.Cwd
		if c.computer != nil { // it is saved here
			folder = claude.Home
		}
		if arg != "" {
			path := pathFrom(folder, arg)
			if filepath.Ext(path) == "" {
				path += ".txt"
			}
			save(path, os.O_EXCL)
			return
		}
		d := gtk.NewFileDialog()
		d.SetTitle("Save the Conversation")
		d.SetInitialFolder(gio.NewFileForPath(folder))
		d.SetInitialName(cmp.Or(e.Name, "conversation.txt"))
		d.Save(context.Background(), &c.pane.win.ApplicationWindow.Window, func(res gio.AsyncResulter) {
			if f, err := d.SaveFinish(res); err == nil && f != nil && f.Path() != "" && !c.closed {
				save(f.Path(), os.O_TRUNC)
			}
		})
	})
}

func (c *Conversation) memory(string) {
	if c.notThere() {
		return
	}
	c.query("get_memory_dialog", nil, func(data json.RawMessage) {
		type entry struct {
			Path, Label, Description string
			Exists                   bool
		}
		var m struct{ Files, Folders, Memories []entry }
		json.Unmarshal(data, &m)
		d := newListDialog("Memory", "Search", 640, 420)
		open := func(path string) {
			gtk.NewFileLauncher(gio.NewFileForPath(path)).Launch(context.Background(), &c.pane.win.ApplicationWindow.Window, nil)
		}
		fill := func() {
			d.clear()
			want := strings.ToLower(d.search.Text())
			for i, list := range [][]entry{m.Files, m.Folders, m.Memories} {
				for _, e := range list {
					name := cmp.Or(e.Label, claude.Base(e.Path))
					if e.Path == "" || !strings.Contains(strings.ToLower(name+e.Path), want) {
						continue
					}
					about := claude.ShortPath(e.Path)
					if i == 0 && !e.Exists {
						about += " (new)"
					}
					d.add(twoLabels(name, about), func() {
						var err error
						if i == 0 && !e.Exists {
							if _, missing := os.Stat(e.Path); missing != nil {
								err = claude.WriteFile(e.Path, nil, 0o644)
							}
						} else if i == 1 {
							err = os.MkdirAll(e.Path, 0o755)
						}
						if err != nil {
							c.Note(err.Error(), true)
							return
						}
						open(e.Path)
					})
				}
			}
			d.selectFirst()
		}
		d.onSearch(fill)
		d.ConnectClosed(c.Focus)
		d.Present(c)
	})
}

// --- lists ---------------------------------------------------------------------------------

func firstLineOf(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(clean(text)), "\n")
	return line
}

// twoLabels is a row of a list: a name, and something about it at the end.
func twoLabels(name, about string) *gtk.Box {
	l := label(name)
	l.SetEllipsize(pango.EllipsizeEnd)
	l.SetHExpand(true)
	r := label(about, "dim-label", "caption")
	r.SetEllipsize(pango.EllipsizeMiddle)
	box := hbox(12)
	box.Append(l)
	box.Append(r)
	return box
}

// chooseCommand puts a command in the prompt.
func (c *Conversation) chooseCommand(title string, list []claude.Command) {
	d := newListDialog(title, "Search", 820, 600)
	fill := func() {
		d.clear()
		words := strings.Fields(strings.ToLower(strings.TrimPrefix(d.search.Text(), "/")))
		for _, k := range list {
			low := strings.ToLower(k.Name + " " + k.Description)
			if k.Name == "" || strings.HasPrefix(k.Name, "__") || slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(low, w) }) {
				continue
			}
			name := label(strings.TrimSpace("/" + k.Name + " " + k.ArgumentHint))
			name.SetEllipsize(pango.EllipsizeEnd)
			name.SetWidthChars(30)
			name.SetMaxWidthChars(30)
			about := label(strings.Join(strings.Fields(clean(k.Description)), " "), "dim-label")
			about.SetEllipsize(pango.EllipsizeEnd)
			about.SetHExpand(true)
			about.SetTooltipText(clean(k.Description))
			box := hbox(12)
			box.Append(name)
			box.Append(about)
			d.add(box, func() { c.setPrompt("/"+k.Name+" ", true) })
		}
		d.selectFirst()
	}
	d.onSearch(fill)
	d.ConnectClosed(c.Focus)
	d.Present(c)
}

func (c *Conversation) listCommands() {
	list := c.allCommands()
	slices.SortStableFunc(list, func(a, b claude.Command) int { return cmp.Compare(a.Name, b.Name) })
	c.chooseCommand("Commands", list)
}

func (c *Conversation) skills(string) {
	c.query("get_skills_dialog", nil, func(data json.RawMessage) {
		var s struct {
			Skills []struct {
				Name, Description, Source string
				Display                   string `json:"display_name"`
			}
		}
		json.Unmarshal(data, &s)
		if len(s.Skills) == 0 {
			c.reply("/skills", "There are no skills. They are folders with a `SKILL.md` in `~/.claude/skills` or the project's `.claude/skills`.")
			return
		}
		var list []claude.Command
		for _, k := range s.Skills {
			list = append(list, claude.Command{Name: cmp.Or(k.Display, k.Name), Description: k.Source + ": " + k.Description})
		}
		c.chooseCommand("Skills", list)
	})
}

func (c *Conversation) tasks(string) {
	type task struct{ id, kind, text string }
	var list []task
	for _, a := range c.S.Agents {
		list = append(list, task{a.ID, cmp.Or(a.Kind, "agent"), a.Text})
	}
	for _, t := range c.S.Background {
		list = append(list, task{t.ID, t.Kind, t.Text})
	}
	if len(list) == 0 {
		c.reply("/tasks", "Nothing runs in the background.")
		return
	}
	d := newListDialog("In the Background", "Search", 640, 360)
	fill := func() {
		d.clear()
		want := strings.ToLower(d.search.Text())
		for _, t := range list {
			if strings.Contains(strings.ToLower(t.kind+t.text), want) {
				d.add(twoLabels(firstLineOf(t.text), t.kind), func() {
					c.pane.win.ask("Stop It?", firstLineOf(t.text), "Stop", func(yes bool) {
						if yes {
							c.S.StopTask(t.id)
						}
					})
				})
			}
		}
		d.selectFirst()
	}
	d.onSearch(fill)
	d.ConnectClosed(c.Focus)
	d.Present(c)
}

// --- in a terminal ---------------------------------------------------------------------------

// inTerminal opens Claude Code's own view with a command: of a new session, or of this one.
func (c *Conversation) inTerminal(command, session string) bool {
	if c.notThere() {
		return false
	}
	words := []string{"exec", "env"}
	for _, e := range claude.AccountEnv(c.Account) { // (a terminal may not pass ours on)
		words = append(words, claude.ShellQuote(e))
	}
	words = append(words, "claude")
	if session != "" {
		words = append(words, "--resume", session)
	}
	words = append(words, claude.ShellQuote(command))
	if err := terminal(c.S.Cwd, strings.Join(words, " ")); err != nil {
		c.Note("No terminal could be opened: "+err.Error(), true)
		return false
	}
	if session == "" {
		c.Note(command+" is open in a terminal", false)
	}
	return true
}

func (c *Conversation) moveToTerminal(command string) {
	if c.notThere() {
		return
	}
	if !c.Resumable() {
		c.hint("There is no conversation yet", 2000)
		return
	}
	c.pane.win.ask("Go On in a Terminal?", "Claude Code can do this only there. This tab closes, and you can open the session here again later.", "Go On There", func(yes bool) {
		if !yes || c.closed || c.pane == nil {
			return
		}
		c.runs = false      // no card says that it stopped
		c.far.stop(func() { // both would write the transcript
			if c.pane == nil {
				return
			}
			if c.inTerminal(command, c.S.ID) {
				c.pane.view.ClosePage(c.pane.view.Page(c))
			} else {
				c.resume = c.Resumable()
				c.start()
			}
		})
	})
}

// offerTerminal is for commands that the app doesn't know and Claude Code has only there.
func (c *Conversation) offerTerminal(text string) {
	name, rest, _ := strings.Cut(strings.TrimSpace(text), " ")
	if c.computer != nil || !strings.HasPrefix(name, "/") || !strings.Contains(rest, "isn't available in this environment") {
		return
	}
	var r *gtk.ListBoxRow
	r = c.card(name+" may work in Claude Code's own view.", nil, "Open a Terminal", func() {
		c.list.Remove(r)
		c.inTerminal(name, "")
	})
}
