package claude

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Version is the installed Claude Code's version, such as "2.1.353"; "" when it can't be run.
func Version() string {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, Shell(), "-lc", "claude --version 2>/dev/null | head -n1").Output()
	v, _, _ := strings.Cut(strings.TrimSpace(string(out)), " ")
	if !versionRe.MatchString(v) {
		return ""
	}
	return v
}

// Program is the path of the claude that sessions run, as the login shell finds it; "" if none.
func Program() string {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, Shell(), "-lc", "command -v claude").Output()
	lines := strings.Split(strings.TrimSpace(string(out)), "\n") // a profile may print too
	if path := lines[len(lines)-1]; filepath.IsAbs(path) {
		return path
	}
	return ""
}

// ProgramNow tells a program file from the one that an update puts in its place: where its
// links lead, its time and its size. "" if it isn't there, as in the middle of an update.
func ProgramNow(path string) string {
	if path == "" { // else it would be the current folder
		return ""
	}
	file, err := filepath.EvalSymlinks(path)
	if err != nil {
		return ""
	}
	st, err := os.Stat(file)
	if err != nil {
		return ""
	}
	return fmt.Sprint(file, " ", st.ModTime().UnixNano(), " ", st.Size())
}

var versionRe = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

// UpdateChannel is the releases Claude Code updates to, as its settings say: "latest" or "stable".
func UpdateChannel() string {
	var f struct {
		Channel string `json:"autoUpdatesChannel"`
	}
	ReadJSON(filepath.Join(ConfigDir(""), "settings.json"), &f)
	if f.Channel == "stable" {
		return "stable"
	}
	return "latest"
}

// releasesURL is where Claude Code's own updater asks for the version of each channel.
var releasesURL = "https://downloads.claude.ai/claude-code-releases/"

// LatestVersion asks which version of Claude Code is out on a channel.
func LatestVersion(channel string) (string, error) {
	client := http.Client{Timeout: 15 * time.Second}
	resp, err := client.Get(releasesURL + channel)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Claude Code's releases: %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 100))
	if err != nil {
		return "", err
	}
	v := strings.TrimSpace(string(data))
	if !versionRe.MatchString(v) {
		return "", fmt.Errorf("Claude Code's releases: not a version: %.40q", v)
	}
	return v, nil
}

// Update runs "claude update", which installs the newest version the way Claude Code was
// installed. out is what it said.
func Update() (out string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	data, err := exec.CommandContext(ctx, Shell(), "-lc", "claude update </dev/null").CombinedOutput()
	return strings.TrimSpace(string(data)), err
}

func semver(v string) []int {
	var n []int
	for _, p := range strings.Split(v, ".") {
		i, err := strconv.Atoi(p)
		if err != nil {
			return nil
		}
		n = append(n, i)
	}
	return n
}

// Newer says whether version a comes after b.
func Newer(a, b string) bool {
	x, y := semver(a), semver(b)
	for i := range max(len(x), len(y)) {
		var p, q int
		if i < len(x) {
			p = x[i]
		}
		if i < len(y) {
			q = y[i]
		}
		if p != q {
			return p > q
		}
	}
	return false
}
