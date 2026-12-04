package claude

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Limit is one of an account's usage limits.
type Limit struct {
	Key     string // e.g. "session", "weekly_all", "weekly_scoped:Opus" (for a model)
	Percent float64
	Resets  time.Time // zero: not known
}

func (l Limit) session() bool {
	return strings.HasPrefix(l.Key, "session") || strings.HasPrefix(l.Key, "five_hour")
}

func (l Limit) scope() string { _, s, _ := strings.Cut(l.Key, ":"); return s }

// Name is "Weekly" or "Session (5 h)", with the model it is for.
func (l Limit) Name() string {
	name := "Weekly"
	if l.session() {
		name = "Session (5 h)"
	}
	if s := l.scope(); s != "" {
		name += " · " + s
	}
	return name
}

// Elapsed is how much of its time has passed, in percent: where the usage would be now if it
// was even until the reset. -1 if that is not known.
func (l Limit) Elapsed(now time.Time) float64 {
	if l.Resets.IsZero() {
		return -1
	}
	length := 7 * 24 * time.Hour
	if l.session() {
		length = 5 * time.Hour
	}
	left := min(length, max(0, l.Resets.Sub(now)))
	return 100 * float64(length-left) / float64(length)
}

// Projected is where the usage is at the reset if it goes on as before.
func (l Limit) Projected(now time.Time) float64 {
	if e := l.Elapsed(now); e >= 1 {
		return 100 * l.Percent / e
	}
	return l.Percent
}

const sessionShown = 90 // percent of the 5 hours from which the short text has them

// UsageText is the limits in short: the projected weekly usage, and the 5 hours when they are
// nearly used up. level is "", "warning" or "error".
func UsageText(limits []Limit, now time.Time) (text, level string) {
	var parts []string
	top := 0.0
	session := false
	for _, l := range limits {
		v, name := l.Projected(now), "wk"
		if l.session() {
			v, name = l.Percent, "5h"
		}
		if l.scope() != "" || l.session() && v <= sessionShown {
			continue
		}
		session = session || l.session()
		top = max(top, v)
		parts = append(parts, fmt.Sprintf("%s %.0f%%", name, v))
	}
	text = strings.Join(parts, " · ")
	if !session {
		text = strings.TrimPrefix(text, "wk ")
	}
	switch {
	case top >= 100:
		level = "error"
	case top >= 90:
		level = "warning"
	}
	return text, level
}

// Duration is "3d 4h", "2h 10m" or "5m".
func Duration(d time.Duration) string {
	m := max(0, int(math.Round(d.Minutes())))
	parts := []string{}
	add := func(n int, unit string) {
		if n > 0 {
			parts = append(parts, fmt.Sprint(n, unit))
		}
	}
	add(m/(24*60), "d")
	add(m/60%24, "h")
	if m < 24*60 {
		add(m%60, "m")
	}
	if len(parts) == 0 {
		return "0m"
	}
	return strings.Join(parts, " ")
}

// --- reading ---------------------------------------------------------------------------

const (
	usageURL   = "https://api.anthropic.com/api/oauth/usage"
	usageStale = 10 * time.Minute
)

// UsageLimits reads an account's limits. The top bar extension asks for them every few minutes and
// keeps the answers; only without a recent one is Claude's API asked, if ask.
func UsageLimits(account string, ask bool) (limits []Limit, err error) {
	name := "history.json"
	if account != "" {
		name = "history-" + account + ".json"
	}
	path := filepath.Join(CacheHome(), "claude-usage-indicator", name)
	if st, e := os.Stat(path); e == nil && time.Since(st.ModTime()) < usageStale {
		if data, e := os.ReadFile(path); e == nil {
			if limits = keptLimits(data); len(limits) > 0 {
				return limits, nil
			}
		}
	}
	if !ask {
		return nil, nil
	}
	var creds struct {
		OAuth struct {
			Token string `json:"accessToken"`
		} `json:"claudeAiOauth"`
	}
	if ReadJSON(credentialsFile(account), &creds); creds.OAuth.Token == "" {
		return nil, errors.New("not logged in")
	}
	req, err := http.NewRequest("GET", usageURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+creds.OAuth.Token)
	req.Header.Set("anthropic-beta", "oauth-2025-04-20")
	req.Header.Set("User-Agent", "claude-terminus")
	res, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errors.New(res.Status)
	}
	return askedLimits(json.NewDecoder(res.Body))
}

// keptLimits is what the extension keeps: for each limit its reset (in minutes) and readings
// (time in ms, percent), the last one the newest.
func keptLimits(data []byte) []Limit {
	var kept map[string]struct {
		Reset   float64      `json:"resetMin"`
		Samples [][2]float64 `json:"samples"`
	}
	if json.Unmarshal(data, &kept) != nil {
		return nil
	}
	var out []Limit
	for key, h := range kept {
		if len(h.Samples) > 0 {
			l := Limit{Key: key, Percent: h.Samples[len(h.Samples)-1][1]}
			if h.Reset > 0 {
				l.Resets = time.Unix(int64(h.Reset*60), 0)
			}
			out = append(out, l)
		}
	}
	return sorted(out)
}

func askedLimits(d *json.Decoder) ([]Limit, error) {
	type old struct {
		Percent float64   `json:"utilization"`
		Resets  time.Time `json:"resets_at"`
	}
	var answer struct {
		Limits []struct {
			Kind    string    `json:"kind"`
			Percent float64   `json:"percent"`
			Resets  time.Time `json:"resets_at"`
			Scope   struct {
				Model struct {
					Name string `json:"display_name"`
				} `json:"model"`
				Surface string `json:"surface"`
			} `json:"scope"`
		} `json:"limits"`
		FiveHour *old `json:"five_hour"`
		SevenDay *old `json:"seven_day"`
	}
	if err := d.Decode(&answer); err != nil {
		return nil, err
	}
	var out []Limit
	for _, l := range answer.Limits {
		key := l.Kind
		if scope := cmp.Or(l.Scope.Model.Name, l.Scope.Surface); scope != "" {
			key += ":" + scope
		}
		out = append(out, Limit{key, l.Percent, l.Resets})
	}
	if len(out) == 0 {
		for key, l := range map[string]*old{"five_hour": answer.FiveHour, "seven_day": answer.SevenDay} {
			if l != nil {
				out = append(out, Limit{key, l.Percent, l.Resets})
			}
		}
	}
	return sorted(out), nil
}

// sorted puts the 5 hours first, then the week, then single models.
func sorted(limits []Limit) []Limit {
	slices.SortFunc(limits, func(a, b Limit) int {
		if a.session() != b.session() {
			if a.session() {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(a.scope(), b.scope()), cmp.Compare(a.Key, b.Key))
	})
	return limits
}
