package claude

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// Ask runs a claude, of an account ("" the main one), in dir, without tools, MCP servers, slash
// commands or a session kept, and gives its answer to message.
func Ask(account, dir, model, system, message string, timeout time.Duration) (string, error) {
	env := append(os.Environ(), AccountEnv(account)...)
	if account == "" && LentToken != nil {
		if t := LentToken(); t != "" {
			env = append(env, TokenEnv+t)
		}
	}
	return ask(env, dir, model, system, message, timeout)
}

// TokenEnv is the variable that claude takes a token of "claude setup-token" from. It goes before a login.
const TokenEnv = "CLAUDE_CODE_OAUTH_TOKEN="

// LentToken is one that another computer lends to the main account; "" or nil: none.
var LentToken func() string

// CheckToken has Claude answer with a token, and nothing else that could log it in.
func CheckToken(token string) error {
	if err := os.MkdirAll(StateHome(), 0o700); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(StateHome(), "claude-token-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return strings.HasPrefix(kv, "ANTHROPIC_") || strings.HasPrefix(kv, "CLAUDE_")
	})
	if _, err := ask(append(env, "CLAUDE_CONFIG_DIR="+dir, TokenEnv+token), dir, "haiku", "Answer with one word.", "Say OK", time.Minute); err != nil {
		return fmt.Errorf("Claude doesn't take this token: %w", err)
	}
	return nil
}

func ask(env []string, dir, model, system, message string, timeout time.Duration) (string, error) {
	words := []string{"exec", "claude", "-p", "--model", ShellQuote(model), "--output-format", "json", "--no-session-persistence",
		"--tools", "''", "--strict-mcp-config", "--disable-slash-commands",
		"--system-prompt", ShellQuote(system)}
	cmd := exec.Command(Shell(), "-lc", strings.Join(words, " "))
	cmd.Dir = dir
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	cmd.Env = env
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
