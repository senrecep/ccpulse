// Package limits computes the 5-hour and weekly rate-limit windows, pace and time-to-100%.
package limits

import (
	"fmt"
	"time"

	"github.com/senrecep/ccpulse/internal/account"
	"github.com/senrecep/ccpulse/internal/config"
	"github.com/senrecep/ccpulse/internal/input"
)

// Win is one rate-limit window.
type Win struct {
	Pct    float64
	Reset  time.Time // zero if unknown
	Dur    time.Duration
	Cached bool // from ~/.claude.json cachedUsageUtilization rather than stdin
}

const (
	FiveHour = 5 * time.Hour
	Week     = 7 * 24 * time.Hour
)

// Epoch converts optional epoch seconds; nil or 0 is the zero time.
func Epoch(f *float64) time.Time {
	if f == nil || *f <= 0 {
		return time.Time{}
	}
	return time.Unix(int64(*f), 0)
}

// ISO parses an RFC 3339 time, zero on failure.
func ISO(s string) time.Time { t, _ := time.Parse(time.RFC3339Nano, s); return t }

// Pace is used% / elapsed%. ok is false early in the window, where the ratio is noise.
func Pace(w Win, now time.Time, opt config.Limit) (p float64, ok bool) {
	if w.Reset.IsZero() {
		return 0, false
	}
	el := now.Sub(w.Reset.Add(-w.Dur))
	if el.Minutes() < opt.MinElapsedMinutes || el.Seconds() < w.Dur.Seconds()*opt.MinElapsedPct/100 || el > w.Dur || el <= 0 {
		return 0, false
	}
	return w.Pct / (100 * el.Seconds() / w.Dur.Seconds()), true
}

// ETA is the time until 100% at the current burn rate.
func ETA(w Win, now time.Time) time.Duration {
	el := now.Sub(w.Reset.Add(-w.Dur))
	if w.Pct <= 0 {
		return 0
	}
	return time.Duration((100 - w.Pct) / (w.Pct / el.Seconds()) * float64(time.Second))
}

// FmtDur prints 37m, 2h05m or 4d10h.
func FmtDur(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	m := int(d.Minutes())
	switch {
	case m < 60:
		return fmt.Sprintf("%dm", m)
	case m < 24*60:
		return fmt.Sprintf("%dh%02dm", m/60, m%60)
	}
	return fmt.Sprintf("%dd%dh", m/(24*60), m%(24*60)/60)
}

func maxAge(l config.Limit) time.Duration {
	return time.Duration(l.UsageCacheMaxAgeMinutes * float64(time.Minute))
}

// Windows returns the 5h and 7d windows, nil when absent or already reset. Without stdin
// rate_limits a subscription falls back to the usage cache when the segment allows it.
func Windows(in *input.Input, a *account.File, auth string, now time.Time, h5opt, wkopt config.Limit) (h5, wk *Win) {
	mk := func(w *input.Window, dur time.Duration) *Win {
		if w == nil || w.UsedPct == nil {
			return nil
		}
		return &Win{Pct: *w.UsedPct, Reset: Epoch(w.ResetsAt), Dur: dur}
	}
	mkc := func(w *account.CacheWin, dur time.Duration, opt config.Limit) *Win {
		if !opt.UseUsageCache || w == nil || w.Utilization == nil || !account.UsageFresh(a, now, maxAge(opt)) {
			return nil
		}
		return &Win{Pct: *w.Utilization, Reset: ISO(w.ResetsAt), Dur: dur, Cached: true}
	}
	if rl := in.RateLimits; rl != nil {
		h5, wk = mk(rl.FiveHour, FiveHour), mk(rl.SevenDay, Week)
	} else if auth == "sub" && a.Usage != nil && a.Usage.Utilization != nil {
		u := a.Usage.Utilization
		h5, wk = mkc(u.FiveHour, FiveHour, h5opt), mkc(u.SevenDay, Week, wkopt)
	}
	alive := func(w *Win) *Win {
		if w != nil && !w.Reset.IsZero() && !w.Reset.After(now) {
			return nil
		}
		return w
	}
	return alive(h5), alive(wk)
}

// Scoped is a per-model weekly limit from the usage cache.
type Scoped struct {
	Model string
	Pct   float64
}

// ScopedModels lists per-model weekly limits at or above opt.ScopedMinPct.
func ScopedModels(a *account.File, now time.Time, opt config.Weekly) []Scoped {
	if !account.UsageFresh(a, now, maxAge(opt.Limit)) {
		return nil
	}
	var out []Scoped
	for _, l := range a.Usage.Utilization.Limits {
		if l.Kind != "weekly_scoped" || l.Percent == nil || *l.Percent < opt.ScopedMinPct || l.Scope == nil || l.Scope.Model == nil {
			continue
		}
		if t := ISO(l.ResetsAt); !t.IsZero() && !t.After(now) {
			continue
		}
		out = append(out, Scoped{l.Scope.Model.DisplayName, *l.Percent})
	}
	return out
}
