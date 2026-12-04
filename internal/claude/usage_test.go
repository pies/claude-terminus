package claude

import (
	"encoding/json"
	"strings"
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

func TestLimits(t *testing.T) {
	kept := keptLimits([]byte(`{"weekly_scoped:Opus":{"resetMin":20,"samples":[[1,2]]},
		"weekly_all":{"resetMin":10,"samples":[[1,2],[2,27]]},"session":{"resetMin":null,"samples":[[1,5]]},"x":{"samples":[]}}`))
	if len(kept) != 3 || kept[0].Name() != "Session (5 h)" || !kept[0].Resets.IsZero() ||
		kept[1] != (Limit{"weekly_all", 27, time.Unix(600, 0)}) || kept[2].Name() != "Weekly · Opus" {
		t.Errorf("%+v", kept)
	}
	for in, want := range map[string]string{
		`{"limits":[{"kind":"weekly_all","percent":3,"resets_at":"2026-01-02T03:04:05.123+00:00","scope":null},
		  {"kind":"session","percent":4,"resets_at":null},
		  {"kind":"weekly_scoped","percent":5,"scope":{"model":{"display_name":"Opus"}}}]}`: "session weekly_all weekly_scoped:Opus",
		`{"five_hour":{"utilization":1,"resets_at":"2026-01-02T03:04:05Z"},"seven_day":{"utilization":2},"seven_day_opus":null}`: "five_hour seven_day",
	} {
		limits, err := askedLimits(json.NewDecoder(strings.NewReader(in)))
		var keys []string
		for _, l := range limits {
			keys = append(keys, l.Key)
		}
		if strings.Join(keys, " ") != want || err != nil {
			t.Errorf("%v %v", keys, err)
		}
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
