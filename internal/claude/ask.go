package claude

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Ask runs a claude, of an account ("" the main one), in dir, without tools, MCP servers, slash
// commands or a session kept, and gives its answer to message.
func Ask(account, dir, model, system, message string, timeout time.Duration) (string, error) {
	words := []string{"exec", "claude", "-p", "--model", ShellQuote(model), "--output-format", "json", "--no-session-persistence",
		"--tools", "''", "--strict-mcp-config", "--disable-slash-commands",
		"--system-prompt", ShellQuote(system)}
	cmd := exec.Command(Shell(), "-lc", strings.Join(words, " "))
	cmd.Dir = dir
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	cmd.Env = append(os.Environ(), AccountEnv(account)...)
	cmd.Stdin = strings.NewReader(message)
	cmd.WaitDelay = time.Second
	timer := time.AfterFunc(timeout, func() { cmd.Process.Kill() })
	defer timer.Stop()
	out, err := cmd.Output()
	return askAnswer(out, err)
}

// askAnswer is the answer in what claude -p --output-format json wrote, or why there is none.
func askAnswer(out []byte, err error) (string, error) {
	var r struct {
		Result  string `json:"result"`
		IsError bool   `json:"is_error"`
	}
	if i := strings.Index(string(out), "{"); i >= 0 && json.Unmarshal(out[i:], &r) == nil {
		if r.IsError || r.Result == "" {
			return "", fmt.Errorf("%.300s", "Claude: "+r.Result)
		}
		return r.Result, nil
	}
	text := strings.TrimSpace(string(out))
	if e := (*exec.ExitError)(nil); errors.As(err, &e) && len(e.Stderr) > 0 {
		text = strings.TrimSpace(string(e.Stderr))
	}
	if text == "" {
		text = "claude gave no answer"
	}
	return "", fmt.Errorf("%.300s", text)
}
