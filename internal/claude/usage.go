package claude

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Limit is one of an account's usage limits.
type Limit struct {
	Key     string    `json:"key"` // e.g. "session", "weekly_all", "weekly_scoped:Opus" (for a model)
	Percent float64   `json:"percent"`
	Resets  time.Time `json:"resets,omitzero"` // zero: not known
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

// --- from Claude Code ----------------------------------------------------------------

// Claude Code reports an account's limits in its output (rate_limit_event) with each answer; the
// last report is kept on disk for each account, so a restart of the app shows it at once.

// UsageState is what is known about an account's limits.
type UsageState struct {
	Limits []Limit   `json:"limits"`
	At     time.Time `json:"at"` // when Claude Code reported them
}

func usagePath(account string) string {
	suffix := ""
	if account != "" {
		suffix = "-" + account
	}
	return filepath.Join(CacheHome(), "terminus", "usage"+suffix+".json")
}

// ReadUsage is the account's last reported limits.
func ReadUsage(account string) UsageState {
	var u UsageState
	ReadJSON(usagePath(account), &u)
	return u
}

// SaveUsage keeps the account's limits as just reported. The server calls it, and the app reads them.
func SaveUsage(account string, limits []Limit) {
	if data, err := json.Marshal(UsageState{Limits: limits, At: time.Now()}); err == nil {
		WriteFile(usagePath(account), data, 0o600)
	}
}

// RateLimits reads the limits from a rate_limit_event's rate_limit_info: its unifiedWindows, with
// utilization as a fraction and resetsAt in Unix seconds.
func RateLimits(info json.RawMessage) []Limit {
	var r struct {
		Windows map[string]struct {
			Utilization float64 `json:"utilization"`
			ResetsAt    int64   `json:"resetsAt"`
		} `json:"unifiedWindows"`
	}
	if json.Unmarshal(info, &r) != nil {
		return nil
	}
	var out []Limit
	for name, w := range r.Windows {
		var key string
		switch {
		case name == "five_hour":
			key = "session"
		case name == "seven_day":
			key = "weekly_all"
		case strings.HasPrefix(name, "seven_day_"):
			model := strings.TrimPrefix(name, "seven_day_")
			key = "weekly_scoped:" + strings.ToUpper(model[:1]) + model[1:]
		default:
			continue
		}
		l := Limit{Key: key, Percent: 100 * w.Utilization}
		if w.ResetsAt > 0 {
			l.Resets = time.Unix(w.ResetsAt, 0)
		}
		out = append(out, l)
	}
	return sorted(out)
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
