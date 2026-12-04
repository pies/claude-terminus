// Claude Terminus shows Claude Code sessions in a native conversation view.
package main

import (
	"crypto/rand"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gio/v2"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/ui"
)

const appID = "local.pies.ClaudeTerminus"

func main() {
	resume := flag.String("resume", "", "open this session")
	account := flag.String("account", "", "the Claude account to use")
	model := flag.String("model", "", "the model to start with")
	flag.Parse()

	// Started from a Claude Code session, its variables would change how ours behave.
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); k == "CLAUDECODE" || strings.HasPrefix(k, "CLAUDE_") {
			os.Unsetenv(k)
		}
	}
	dir, _ := os.Getwd()
	if flag.NArg() > 0 {
		dir, _ = filepath.Abs(flag.Arg(0))
	}
	id := newID()
	if *resume != "" {
		id = *resume
		path := claude.FindTranscript(id)
		info, err := claude.ReadInfo(path)
		if err != nil {
			fmt.Fprintln(os.Stderr, "claude-terminus: no such session:", id)
			os.Exit(1)
		}
		if info.Cwd != "" {
			dir = info.Cwd
		}
	}
	if !claude.IsDir(dir) {
		fmt.Fprintln(os.Stderr, "claude-terminus: no such folder:", dir)
		os.Exit(1)
	}

	app := adw.NewApplication(appID, gio.ApplicationNonUnique)
	wait := func() {}
	app.ConnectActivate(func() {
		ui.NewStyle()
		c := ui.NewConversation(id, dir, *account, *model, *resume != "")
		title := adw.NewWindowTitle("New session", claude.ShortPath(dir))
		c.OnChange = func() {
			if c.S.Title != "" {
				title.SetTitle(c.S.Title)
			}
			title.SetSubtitle(claude.ShortPath(c.S.Cwd))
		}
		header := adw.NewHeaderBar()
		header.SetTitleWidget(title)
		view := adw.NewToolbarView()
		view.AddTopBar(header)
		view.SetContent(c)
		win := adw.NewApplicationWindow(&app.Application)
		win.SetTitle("Claude Terminus")
		win.SetDefaultSize(1000, 760)
		win.SetContent(view)
		win.ConnectCloseRequest(func() bool { wait = c.Close(); return false })
		win.Present()
		c.Start()
		c.Focus()
	})
	code := app.Run(os.Args[:1])
	wait()
	os.Exit(code)
}

func newID() string {
	var b [16]byte
	rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
