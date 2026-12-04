package bugs

import (
	"net/url"
	"os"
	"os/user"
	"regexp"
	"strings"
)

const (
	issues    = "https://github.com/pies/claude-terminus/issues/new"
	maxLink   = 7500 // GitHub refuses longer ones
	maxShared = 12000
)

var (
	goroutine = regexp.MustCompile(`(?m)^goroutine \d+ .*\[`)
	homePath  = regexp.MustCompile(`~(/[^\s:"'(),]+)+`)
	source    = regexp.MustCompile(`/[^\s:"']*/(claude-terminus/(?:internal/|main\.go))`)
	modules   = regexp.MustCompile(`/[^\s:"']*/pkg/mod/`)
	account   = regexp.MustCompile(`(^|[\s<>"'(:=,])[\w.+-]+@[\w-]+\.[\w.-]+`) // not a module's version
)

// Crash says that the app ended.
func (r *Report) Crash() bool { return r.Title == crashed }

// Shared is a report's text as others may see it: short, without names and folders of the
// user. They still get to check it.
func (r *Report) Shared() string {
	text, log, _ := strings.Cut(r.Text, "\nLog:\n")
	// Of a crash, the stack of what crashed; the others wait for something.
	if at := goroutine.FindAllStringIndex(text, 3); len(at) > 1 && !strings.Contains(r.Title, "respond") {
		text = text[:at[1][0]]
	}
	text = anonymous(text)
	if len(text) > maxShared {
		text = text[:maxShared] + "\n…"
	}
	if log = strings.TrimSpace(log); log != "" {
		lines := strings.Split(anonymous(log), "\n")
		text = strings.TrimSpace(text) + "\n\nLog:\n" + strings.Join(lines[max(0, len(lines)-25):], "\n")
	}
	return strings.ToValidUTF8(strings.TrimSpace(text), "")
}

func anonymous(text string) string {
	text = modules.ReplaceAllString(text, "")
	text = source.ReplaceAllString(text, "$1")
	if home, err := os.UserHomeDir(); err == nil && len(home) > 1 {
		text = strings.ReplaceAll(text, home, "~")
	}
	text = homePath.ReplaceAllString(text, "~/…")
	text = account.ReplaceAllString(text, "$1…@…")
	var names []string
	if u, err := user.Current(); err == nil {
		names = append(names, u.Username)
		names = append(names, strings.Fields(u.Name)...)
	}
	if h, err := os.Hostname(); err == nil {
		names = append(names, h)
	}
	for _, n := range names {
		if len(n) > 2 {
			text = regexp.MustCompile(`(?i)\b`+regexp.QuoteMeta(n)+`\b`).ReplaceAllString(text, "…")
		}
	}
	return text
}

// Issue is the link to a new issue on GitHub, filled in. A text that is too long for a link is
// cut.
func Issue(title, doing, details string) string {
	body := func(details string) string {
		b := ""
		if doing != "" {
			b = doing + "\n\n"
		}
		return issues + "?" + url.Values{"title": {title}, "body": {b + "```\n" + details + "\n```\n"}}.Encode()
	}
	link := body(details)
	for len(link) > maxLink && details != "" {
		details = strings.ToValidUTF8(details[:len(details)*9/10], "")
		link = body(details + "\n…")
	}
	return link
}

// Now is a report on a problem that the app didn't notice itself.
func Now() *Report {
	return &Report{Title: "", Text: header() + "\n\nLog:\n" + Log()}
}
