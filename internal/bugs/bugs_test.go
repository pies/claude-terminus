package bugs

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The test starts itself, to crash.
func TestMain(m *testing.M) {
	if folder := os.Getenv("BUGS_CRASH"); folder != "" {
		started = started.Add(-time.Minute)
		Start(folder, "GTK 1.2", os.Getenv("BUGS_AGAIN"), nil)
		if os.Getenv("BUGS_HOW") == "end" {
			Ending()
			return
		}
		go func() { panic("the test's panic") }()
		select {}
	}
	os.Exit(m.Run())
}

func run(t *testing.T, folder, how string) (again string) {
	again = filepath.Join(folder, "again")
	script := filepath.Join(folder, "script")
	if err := os.WriteFile(script, []byte("#!/bin/sh\ntouch "+again+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "BUGS_CRASH="+folder, "BUGS_AGAIN="+script, "BUGS_HOW="+how)
	cmd.Run()
	return again
}

func exists(path string) bool { _, err := os.Stat(path); return err == nil }

func TestCrash(t *testing.T) {
	folder := t.TempDir()
	again := run(t, folder, "crash")
	for range 50 {
		if exists(again) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !exists(again) {
		t.Error("it was not started again")
	}
	dir = folder
	all := unseen()
	if len(all) != 1 {
		t.Fatal(len(all), "reports")
	}
	r := all[0]
	for _, part := range []string{"the test's panic", "Version ", "GTK 1.2", "INFO started", "goroutine "} {
		if !strings.Contains(r.Text, part) {
			t.Errorf("no %q in:\n%s", part, r.Text)
		}
	}
	if r.Title != crashed || !exists(r.Path) || len(unseen()) != 0 {
		t.Error(r.Title, r.Path)
	}
}

func TestEnd(t *testing.T) {
	folder := t.TempDir()
	again := run(t, folder, "end")
	time.Sleep(1500 * time.Millisecond)
	dir = folder
	if exists(again) || len(unseen()) != 0 {
		t.Error("an end is not a crash")
	}
}

func TestPanic(t *testing.T) {
	dir = t.TempDir()
	var got []*Report
	found = func(r *Report) { got = append(got, r) }
	defer func() { found = nil }()
	for range 2 {
		func() {
			defer Catch()
			var m map[string]int
			m["a"] = 1
		}()
	}
	if len(got) != 1 || !strings.HasPrefix(got[0].Title, "Error: assignment to entry in nil map (bugs_test.go:") {
		t.Fatal(got)
	}
}

func TestPlace(t *testing.T) {
	maps := "730b82800000-730b829e0000 r--p 00000000 103:02 1 /usr/lib/libgtk-4.so.1\n" +
		"730b829e0000-730b82f00000 r-xp 001e0000 103:02 1 /usr/lib/libgtk-4.so.1\n"
	got := place("SIGSEGV\nPC=0x730b829f5e07 m=0 sigcode=1\nx", maps)
	if want := "\nin libgtk-4.so.1 at 0x1f5e07\nx"; !strings.HasSuffix(got, want) {
		t.Error(got)
	}
}

func TestShared(t *testing.T) {
	home, _ := os.UserHomeDir()
	r := &Report{Title: crashed, Text: crashed + "\n\ngoroutine 1 [running]:\nmain.x()\n\t" + home + "/Work/claude-terminus/internal/ui/pane.go:12 +0x1\n" +
		"\t" + home + "/go/pkg/mod/github.com/a/b@v0.4.2-0.2026/c.go:3\n\ngoroutine 2 [select]:\nother()\n\nLog:\nWARN cannot read " +
		home + "/Work/secret/a.txt of me@example.com"}
	got := r.Shared()
	for _, no := range []string{home, "secret", "example", "other()"} {
		if strings.Contains(got, no) {
			t.Errorf("%q in:\n%s", no, got)
		}
	}
	for _, yes := range []string{"claude-terminus/internal/ui/pane.go:12", "github.com/a/b@v0.4.2-0.2026/c.go:3", "WARN cannot read ~/…"} {
		if !strings.Contains(got, yes) {
			t.Errorf("no %q in:\n%s", yes, got)
		}
	}
	if link := Issue("t", "d", strings.Repeat("é\n", 20000)); len(link) > maxLink+100 {
		t.Error(len(link))
	}
}
