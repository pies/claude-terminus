// Terminus shows Claude Code sessions in a native conversation view.
package main

import (
	_ "embed"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	"github.com/godbus/dbus/v5"

	"terminus/internal/claude"
	"terminus/internal/inspect"
	"terminus/internal/server"
	"terminus/internal/todo"
	"terminus/internal/ui"
)

const appID = "local.pies.Terminus"

//go:embed CHANGELOG.md
var changelog string

// The id it had as Claude Terminus: one that still runs gets what is opened, so that there never are two.
const oldID = "local.pies.ClaudeTerminus"

func runningID() string {
	if bus, err := dbus.SessionBus(); err == nil {
		defer bus.Close()
		var has bool
		if bus.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, oldID).Store(&has) == nil && has {
			return oldID
		}
	}
	return appID
}

func main() {
	claude.MoveFolders()
	// "terminus todo …" reads and changes the To Do list, and "terminus mcp" is the Terminus
	// MCP server the app starts with its sessions; neither needs GTK. They
	// come first: the app's variables (CLAUDE_TERMINUS_…) are for them. "terminus debug" asks
	// the running app what it uses memory and CPU for.
	if len(os.Args) > 1 && os.Args[1] == "todo" {
		cwd, _ := os.Getwd()
		if name := server.ListKeeper(); name != "" {
			fmt.Fprintf(os.Stderr, "terminus todo: the to-do list is on %s, the main server\n", name)
			os.Exit(1)
		}
		os.Exit(todo.CLI(os.Args[2:], cwd, os.Stdout, os.Stderr))
	}
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		cwd, _ := os.Getwd()
		if err := todo.MCP(os.Stdin, os.Stdout, cwd, server.AskMCP); err != nil {
			fmt.Fprintln(os.Stderr, "terminus mcp:", err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	if len(os.Args) > 1 && os.Args[1] == "serve" { // the sessions, without a window
		if exe, err := os.Executable(); err == nil {
			server.AppCommand = []string{exe}
		}
		os.Exit(server.Run())
	}
	if len(os.Args) > 1 && os.Args[1] == "debug" {
		os.Exit(inspect.CLI(os.Args[2:], inspect.Socket(claude.StateHome()), os.Stdout, os.Stderr))
	}
	// Started from a Claude Code session, its variables would change how ours behave.
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); k == "CLAUDECODE" || strings.HasPrefix(k, "CLAUDE_") {
			os.Unsetenv(k)
		}
	}
	ui.Changelog = changelog
	setUpPlatform()
	os.Args = platformArgs(os.Args)
	// A second start opens its tab in the app that runs already.
	application := adw.NewApplication(runningID(), gio.ApplicationHandlesCommandLine)
	app := ui.NewApp(application)
	application.ConnectCommandLine(func(cmd *gio.ApplicationCommandLine) int { return run(app, cmd.Arguments(), cmd.Cwd()) })
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	go func() {
		<-stop
		glib.IdleAdd(app.Quit)
	}()
	code := application.Run(os.Args)
	app.Wait()
	if program := app.Restart(); program != "" {
		fmt.Fprintln(os.Stderr, "terminus:", syscall.Exec(program, os.Args[:1], os.Environ()))
	}
	os.Exit(code)
}

func run(app *ui.App, args []string, cwd string) int {
	flags := flag.NewFlagSet("terminus", flag.ContinueOnError)
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "terminus [options] [folder]: without a folder or session, the tabs of last time")
		flags.PrintDefaults()
	}
	resume := flags.String("resume", "", "open this session")
	account := flags.String("account", "", "the Claude account to use (else the project's, or the one chosen last)")
	model := flags.String("model", "", "the model to start with")
	task := flags.String("task", "", "show this task in To Do: the list's ID, a slash and the task's")
	fresh := flags.Bool("new-window", false, "open a window")
	if flags.Parse(args[1:]) != nil {
		return 2
	}
	w := app.Show()
	given := false
	flags.Visit(func(f *flag.Flag) { given = given || f.Name == "account" })
	if !given {
		*account = w.Account()
	}
	if *fresh {
		app.ActivateAction("new-window", nil)
		return 0
	}
	switch {
	case *task != "":
		app.ShowTask(*task)
	case *resume != "" && app.GoTo(*resume):
	case *resume != "":
		info, err := claude.ReadInfo(claude.FindTranscript(*resume))
		if err != nil {
			fmt.Fprintln(os.Stderr, "terminus: no such session:", *resume)
			return 1
		}
		w.OpenSession(info, *account, *model)
	case flags.NArg() > 0:
		dir := flags.Arg(0)
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(cwd, dir)
		}
		if !claude.IsDir(dir) {
			fmt.Fprintln(os.Stderr, "terminus: no such folder:", dir)
			return 1
		}
		w.OpenNew(dir, *account, *model)
	}
	return 0
}
