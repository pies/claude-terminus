package ui

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"claude-terminus/internal/bugs"
	"claude-terminus/internal/claude"
)

// idle runs f in the main loop, soon. An error in it is reported, and the app goes on.
func idle(f func()) {
	glib.IdleAdd(func() {
		defer bugs.Catch()
		f()
	})
}

// after runs f in so many milliseconds, and again while it returns true.
func after(ms uint, f func() bool) {
	glib.TimeoutAdd(ms, func() (again bool) {
		defer bugs.Catch()
		return f()
	})
}

// watchBugs runs once, before anything that could go wrong.
func (a *App) watchBugs() {
	a.problems = bugs.Start(filepath.Join(claude.StateHome(), "claude-terminus", "reports"), versions(), program,
		func(r *bugs.Report) { glib.IdleAdd(func() { a.showProblem(r) }) })
	after(3000, func() bool { bugs.Alive(); return true })
	bugs.Paused = menuOpen
	watchMenus()
	bugs.WatchLoop()
}

// showProblems tells what happened in the last run.
func (a *App) showProblems() {
	for _, r := range a.problems {
		a.showProblem(r)
	}
	a.problems = nil
}

func (a *App) showProblem(r *bugs.Report) {
	w := a.active()
	if w == nil || a.frozen {
		return
	}
	w.bugBar.show(r)
}

// bugBar is a strip under the header that tells about a problem, until it is closed.
type bugBar struct {
	*gtk.Box
	text   *gtk.Label
	report *bugs.Report
}

func newBugBar(w *Window) *bugBar {
	b := &bugBar{Box: hbox(8, "bug-bar"), text: label("")}
	b.text.SetHExpand(true)
	b.text.SetEllipsize(pango.EllipsizeEnd)
	icon := gtk.NewImageFromIconName("dialog-warning-symbolic")
	icon.AddCSSClass("warning")
	details := gtk.NewButtonWithLabel("Details…")
	details.ConnectClicked(func() { b.SetVisible(false); w.reportBug(b.report) })
	for _, c := range []gtk.Widgetter{icon, b.text, details, iconButton("window-close-symbolic", "Close", func() {
		b.SetVisible(false)
		w.refocus()
	})} {
		b.Append(c)
	}
	b.SetVisible(false)
	return b
}

func (b *bugBar) show(r *bugs.Report) {
	b.report = r
	text := clean(r.Title)
	if r.Crash() {
		text += " and has started again. Your tabs and what you typed are back."
	}
	b.text.SetText(text)
	b.text.SetTooltipText(clean(r.Title))
	b.SetVisible(true)
}

func versions() string {
	system := "Linux"
	if mac {
		system = "macOS"
		if out, err := exec.Command("sw_vers", "-productVersion").Output(); err == nil {
			system += " " + strings.TrimSpace(string(out))
		}
		system += " " + runtime.GOARCH
	} else if data, err := os.ReadFile("/etc/os-release"); err == nil {
		for _, l := range strings.Split(string(data), "\n") {
			if v, ok := strings.CutPrefix(l, "PRETTY_NAME="); ok {
				system = strings.Trim(v, `"`)
			}
		}
	}
	s := fmt.Sprintf("GTK %d.%d.%d, libadwaita %d.%d.%d, %s", gtk.GetMajorVersion(), gtk.GetMinorVersion(), gtk.GetMicroVersion(),
		adw.GetMajorVersion(), adw.GetMinorVersion(), adw.GetMicroVersion(), system)
	if desktop := strings.TrimSpace(os.Getenv("XDG_CURRENT_DESKTOP") + " " + os.Getenv("XDG_SESSION_TYPE")); desktop != "" {
		s += ", " + desktop
	}
	return s
}

// sourceFolder is the app's, if it runs from there.
func sourceFolder() string {
	folder := filepath.Dir(program)
	if data, err := os.ReadFile(filepath.Join(folder, "go.mod")); err != nil || !strings.HasPrefix(string(data), "module claude-terminus") {
		return ""
	}
	return folder
}

// reportBug shows what is known about a problem (nil: one that the app didn't notice), and
// where it can go. It goes nowhere by itself.
func (w *Window) reportBug(r *bugs.Report) {
	noticed := r != nil
	if !noticed {
		r = bugs.Now()
	}
	d := adw.NewDialog()
	d.SetTitle("Report a Problem")
	d.SetContentWidth(720)
	d.SetContentHeight(620)

	box := vbox(12, "bug-report")
	if noticed {
		box.Append(wrapped(clean(r.Title), "title-4"))
	}
	doing := gtk.NewEntry()
	doing.SetPlaceholderText("What did you do, and what went wrong?")
	box.Append(doing)
	details := gtk.NewTextView()
	details.SetMonospace(true)
	details.SetWrapMode(gtk.WrapWordChar)
	details.Buffer().SetText(clean(r.Shared()))
	details.SetAcceptsTab(false)
	scroll := gtk.NewScrolledWindow()
	scroll.SetChild(details)
	scroll.SetVExpand(true)
	scroll.AddCSSClass("bug-details")
	box.Append(scroll)
	box.Append(wrapped("Nothing is sent by itself. Names and folders are left out, but check the text: issues on GitHub are public. You can change it here and there.", "dim-label", "caption"))

	text := func() string {
		b := details.Buffer()
		return b.Text(b.StartIter(), b.EndIter(), false)
	}
	title := func() string {
		switch what := strings.TrimSpace(doing.Text()); {
		case noticed && what != "":
			return r.Title + ": " + what
		case noticed:
			return r.Title
		default:
			return what
		}
	}
	buttons := hbox(8)
	buttons.SetHAlign(gtk.AlignEnd)
	add := func(name, tip string, f func(), css ...string) {
		b := gtk.NewButtonWithLabel(name)
		b.SetTooltipText(tip)
		b.SetCSSClasses(css)
		b.ConnectClicked(f)
		buttons.Append(b)
	}
	if noticed {
		add("Show File", "The whole report: "+r.Path, func() {
			gtk.NewFileLauncher(gio.NewFileForPath(r.Path)).OpenContainingFolder(context.Background(), &w.ApplicationWindow.Window, nil)
		})
	}
	add("Copy", "Copy the text", func() {
		w.Clipboard().SetText(strings.TrimSpace(title() + "\n\n" + text()))
		w.toasts.AddToast(adw.NewToast("Copied"))
		d.Close()
	})
	if folder := sourceFolder(); folder != "" {
		add("Fix with Claude", "Open a session in "+folder+", with the report in the prompt", func() {
			prompt := "Claude Terminus has a bug. Find the cause, fix it and test it.\n\n" + title() + "\n\n"
			if noticed {
				prompt += "The whole report is in " + r.Path + ". In short:\n\n"
			}
			d.Close()
			w.OpenNew(folder, w.Account(), "")
			if c := w.current(); c != nil {
				c.setPrompt(prompt+text(), true)
			}
		})
	}
	add("Report on GitHub…", "Opens the browser with the text filled in", func() {
		w.open(bugs.Issue(title(), "", text()))
		d.Close()
	}, "suggested-action")
	box.Append(buttons)

	view := adw.NewToolbarView()
	view.AddTopBar(adw.NewHeaderBar())
	view.SetContent(box)
	d.SetChild(view)
	d.ConnectClosed(w.refocus)
	d.Present(w)
	doing.GrabFocus()
}

func (w *Window) open(link string) {
	openLink(link, w)
}

func warn(what string, err error) { slog.Warn(what, "err", err) }
