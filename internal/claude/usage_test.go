package claude

import (
	"encoding/json"
	"math"
	"testing"
	"time"
)

func TestUsage(t *testing.T) {
	now := time.Unix(1_000_000_000, 0)
	week := func(pct float64, left time.Duration) Limit { return Limit{"weekly_all", pct, now.Add(left)} }
	half := 84 * time.Hour
	for _, c := range []struct {
		limits      []Limit
		text, level string
	}{
		{nil, "", ""},
		{[]Limit{week(27, half)}, "54%", ""},
		{[]Limit{{"session", 80, now}, week(27, half)}, "54%", ""},
		{[]Limit{{"session", 95, now}, week(27, half)}, "5h 95% · wk 54%", "warning"},
		{[]Limit{week(60, half), {"weekly_scoped:Opus", 100, now}}, "120%", "error"},
		{[]Limit{week(3, 7*24*time.Hour)}, "3%", ""}, // just reset: too early to tell
		{[]Limit{{"weekly_all", 40, time.Time{}}}, "40%", ""},
	} {
		if text, level := UsageText(c.limits, now); text != c.text || level != c.level {
			t.Errorf("%v: %q %q", c.limits, text, level)
		}
	}
}

func TestRateLimits(t *testing.T) {
	// As Claude Code 2.1 sends it in a rate_limit_event.
	info := json.RawMessage(`{"status":"allowed","resetsAt":1796499600,"rateLimitType":"five_hour",
		"unifiedWindows":{"five_hour":{"utilization":0.2,"resetsAt":1796499600,"status":"allowed"},
		"seven_day":{"utilization":0.09,"resetsAt":1797040800,"status":"allowed"},
		"seven_day_opus":{"utilization":0.5,"status":"allowed"},"other":{"utilization":1}}}`)
	limits := RateLimits(info)
	if len(limits) != 3 || limits[0] != (Limit{"session", 20, time.Unix(1796499600, 0)}) ||
		limits[1].Key != "weekly_all" || math.Abs(limits[1].Percent-9) > 1e-9 ||
		limits[2].Name() != "Weekly · Opus" || !limits[2].Resets.IsZero() {
		t.Errorf("%+v", limits)
	}
	if RateLimits(json.RawMessage(`{"status":"allowed"}`)) != nil || RateLimits(nil) != nil {
		t.Error("limits from nothing")
	}
}

func TestDuration(t *testing.T) {
	for d, want := range map[time.Duration]string{-time.Hour: "0m", 5 * time.Minute: "5m", 2 * time.Hour: "2h",
		130 * time.Minute: "2h 10m", 76*time.Hour + 5*time.Minute: "3d 4h", 48 * time.Hour: "2d"} {
		if got := Duration(d); got != want {
			t.Errorf("%v: %s", d, got)
		}
	}
}

func TestSaveUsage(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if u := ReadUsage("test"); len(u.Limits) != 0 || !u.At.IsZero() {
		t.Fatal(u)
	}
	SaveUsage("test", []Limit{{Key: "weekly_all", Percent: 3}})
	if u := ReadUsage("test"); len(u.Limits) != 1 || u.Limits[0].Percent != 3 || time.Since(u.At) > time.Minute {
		t.Fatal(u)
	}
	if u := ReadUsage(""); len(u.Limits) != 0 {
		t.Fatal("another account's limits", u)
	}
}
