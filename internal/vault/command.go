// Package vault gives sessions AWS credentials from aws-vault.
//
// Sessions get an address of the app's, which stays the same, and ask there for credentials
// when they need some. The app runs a short aws-vault for them, at the moment the user can
// touch their YubiKey or enter their passphrase. So nothing waits for aws-vault to start, and
// there is nothing that can go stale.
package vault

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Command is an "aws-vault exec" command, as one would put before a program.
type Command struct {
	Env     []string // for aws-vault
	Binary  string
	Flags   []string
	Profile string
	Tab     []string // for the sessions: what comes after "-- env"
}

var (
	assignment = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	withValue  = []string{"-d", "--duration", "-t", "--mfa-token", "--region", "--prompt", "--server-port", "--backend", "--keychain",
		"--secret-service-collection", "--pass-dir", "--pass-cmd", "--pass-prefix", "--file-dir"}
	// They are about the program that exec runs.
	execOnly = []string{"-s", "--server", "--no-server", "--ecs-server", "--no-ecs-server", "--ec2-server", "--no-ec2-server",
		"--lazy", "--no-lazy", "-j", "--json"}
)

// Parse reads a command such as
//
//	TTL=12h aws-vault exec --prompt ykman --ecs-server work -- env X=1
func Parse(text string) (c Command, ok bool) {
	words := split(text)
	for len(words) > 0 && assignment.MatchString(words[0]) {
		c.Env, words = append(c.Env, words[0]), words[1:]
	}
	i := slices.Index(words, "exec")
	if i < 1 {
		return c, false
	}
	c.Binary = words[0]
	c.Flags = slices.Clone(words[1:i])
	words = words[i+1:]
	for len(words) > 0 && strings.HasPrefix(words[0], "-") && words[0] != "--" {
		n := 1
		if slices.Contains(withValue, words[0]) {
			n = min(2, len(words))
		}
		if !slices.Contains(execOnly, words[0]) && words[0] != "--server-port" {
			c.Flags = append(c.Flags, words[:n]...)
		}
		words = words[n:]
	}
	if len(words) == 0 || words[0] == "--" {
		return c, false
	}
	c.Profile, words = words[0], words[1:]
	if len(words) > 0 && words[0] == "--" {
		words = words[1:]
	}
	if len(words) > 0 && words[0] == "env" {
		for _, w := range words[1:] {
			if !assignment.MatchString(w) {
				break
			}
			c.Tab = append(c.Tab, w)
		}
	}
	return c, true
}

// split is how a shell splits words, with quotes.
func split(text string) (out []string) {
	var word strings.Builder
	in, quote := false, rune(0)
	escaped := false
	for _, r := range text {
		switch {
		case escaped:
			word.WriteRune(r)
			escaped = false
		case r == '\\' && quote != '\'':
			in, escaped = true, true
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			word.WriteRune(r)
		case r == '\'' || r == '"':
			in, quote = true, r
		case unicode.IsSpace(r):
			if in {
				out = append(out, word.String())
				word.Reset()
			}
			in = false
		default:
			in = true
			word.WriteRune(r)
		}
	}
	if in {
		out = append(out, word.String())
	}
	return out
}

// --- ~/.aws/config ---------------------------------------------------------------------

func readConfig() map[string]map[string]string {
	path := os.Getenv("AWS_CONFIG_FILE")
	if path == "" {
		home, _ := os.UserHomeDir()
		path = filepath.Join(home, ".aws", "config")
	}
	data, _ := os.ReadFile(path)
	out := map[string]map[string]string{}
	var section map[string]string
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSpace(line)
		for _, mark := range []string{" #", " ;", "\t#", "\t;"} {
			line, _, _ = strings.Cut(line, mark)
		}
		if line == "" || strings.ContainsAny(line[:1], "#;") {
			continue
		}
		if name, ok := strings.CutPrefix(line, "["); ok {
			name = strings.Join(strings.Fields(strings.TrimSuffix(strings.TrimSpace(name), "]")), " ")
			section = map[string]string{}
			out[strings.TrimPrefix(name, "profile ")] = section
		} else if key, value, ok := strings.Cut(line, "="); ok && section != nil {
			section[strings.TrimSpace(key)] = strings.TrimSpace(value)
		}
	}
	return out
}

// chain is the profile and those it takes credentials or settings from.
func chain(config map[string]map[string]string, profile string) []string {
	out := []string{profile}
	for i := 0; i < len(out) && len(out) < 10; i++ {
		for _, key := range []string{"source_profile", "include_profile"} {
			if v := config[out[i]][key]; v != "" && !slices.Contains(out, v) {
				out = append(out, v)
			}
		}
	}
	return out
}

// tabEnv is what sessions get besides the address to ask.
func (c Command) tabEnv() []string {
	out := []string{"AWS_VAULT=" + c.Profile}
	region := ""
	if i := slices.Index(c.Flags, "--region"); i >= 0 && i+1 < len(c.Flags) {
		region = c.Flags[i+1]
	}
	config := readConfig()
	for _, p := range chain(config, c.Profile) {
		if region == "" {
			region = config[p]["region"]
		}
	}
	if region != "" {
		out = append(out, "AWS_REGION="+region, "AWS_DEFAULT_REGION="+region)
	}
	return append(out, c.Tab...)
}

// --- aws-vault list --------------------------------------------------------------------

// cached reads "aws-vault list": how long the best session of any of the profiles still
// lasts (0: there is none), and which of them has the credentials.
func cached(list string, profiles []string) (left time.Duration, owner string) {
	owner = profiles[len(profiles)-1]
	found := false
	for line := range strings.Lines(list) {
		f := strings.Fields(line)
		if len(f) < 2 || !slices.Contains(profiles, f[0]) {
			continue
		}
		if f[1] != "-" && !found {
			owner, found = f[0], true
		}
		for _, s := range f[2:] {
			if d, err := time.ParseDuration(strings.TrimSuffix(s[strings.LastIndex(s, ":")+1:], ",")); err == nil {
				left = max(left, d)
			}
		}
	}
	return left, owner
}

// Left says how long a session lasts.
func Left(d time.Duration) string {
	switch m := int(d.Minutes()); {
	case d <= 0:
		return "ended"
	case m >= 60:
		return strconv.Itoa(m/60) + " h " + strconv.Itoa(m%60) + " min left"
	default:
		return strconv.Itoa(m) + " min left"
	}
}
