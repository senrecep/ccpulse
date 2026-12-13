package limits

import (
	"testing"
	"time"

	"github.com/senrecep/ccpulse/internal/account"
	"github.com/senrecep/ccpulse/internal/config"
	"github.com/senrecep/ccpulse/internal/input"
)

func TestPace(t *testing.T) {
	opt := config.Default().Segments.FiveHour
	reset := time.Unix(1_800_000_000, 0)
	at := func(el time.Duration) time.Time { return reset.Add(-5 * time.Hour).Add(el) }
	cases := []struct {
		pct     float64
		elapsed time.Duration
		ok      bool
		pace    float64
	}{
		{5, 5 * time.Minute, false, 0},    // under 15 minutes: noise
		{20, 20 * time.Minute, false, 0},  // over 15 minutes but under 10% of 5h
		{20, 40 * time.Minute, true, 1.5}, // 13.3% elapsed
		{80, 150 * time.Minute, true, 1.6},
		{25, 150 * time.Minute, true, 0.5},
	}
	for _, c := range cases {
		p, ok := Pace(Win{Pct: c.pct, Reset: reset, Dur: FiveHour}, at(c.elapsed), opt)
		if ok != c.ok || (ok && (p < c.pace-0.01 || p > c.pace+0.01)) {
			t.Errorf("pct=%v el=%v: got %.3f,%v want %.3f,%v", c.pct, c.elapsed, p, ok, c.pace, c.ok)
		}
	}
	opt.MinElapsedMinutes, opt.MinElapsedPct = 0, 0
	if _, ok := Pace(Win{Pct: 5, Reset: reset, Dur: FiveHour}, at(5*time.Minute), opt); !ok {
		t.Error("min_elapsed guards not configurable")
	}
	if got := ETA(Win{Pct: 80, Reset: reset, Dur: FiveHour}, at(150*time.Minute)); got.Round(time.Minute) != 37*time.Minute+30*time.Second && got.Truncate(time.Minute) != 37*time.Minute {
		t.Errorf("eta: %v", got)
	}
}

func TestWindows(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	d := config.Default().Segments
	in, _ := input.Decode([]byte(`{"rate_limits":{"five_hour":{"used_percentage":40,"resets_at":1800003600},"seven_day":{"used_percentage":10,"resets_at":1799999000}}}`))
	h5, wk := Windows(in, &account.File{}, "sub", now, d.FiveHour, d.Weekly.Limit)
	if h5 == nil || h5.Pct != 40 || wk != nil {
		t.Errorf("windows: %+v %+v (a reset window must be dropped)", h5, wk)
	}
	pct := 47.0
	a := &account.File{OAuth: &account.OAuth{AccountUUID: "u"}, Usage: &account.UsageCache{AccountUUID: "u", FetchedAtMs: float64(now.UnixMilli()),
		Utilization: &account.Utilization{FiveHour: &account.CacheWin{Utilization: &pct, ResetsAt: "2027-01-15T10:00:00Z"}}}}
	empty, _ := input.Decode([]byte(`{}`))
	if h5, _ := Windows(empty, a, "sub", now, d.FiveHour, d.Weekly.Limit); h5 == nil || !h5.Cached || h5.Pct != 47 {
		t.Errorf("cache fallback: %+v", h5)
	}
	if h5, _ := Windows(empty, a, "API", now, d.FiveHour, d.Weekly.Limit); h5 != nil {
		t.Error("cache used for non-subscription")
	}
}
