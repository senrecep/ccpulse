package config

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// PaletteRoles are the theme color roles segments draw with.
var PaletteRoles = []string{"muted", "good", "warn", "high", "critical", "accent", "separator"}

// Validate resets invalid values to their defaults and describes each fix.
func (c *Config) Validate() []string {
	var w []string
	warn := func(f string, a ...any) { w = append(w, fmt.Sprintf(f, a...)) }
	d := Default()

	w = append(w, enums(reflect.ValueOf(c).Elem(), reflect.ValueOf(d).Elem(), "")...)

	bases := c.Segments.Bases()
	known := func(path string, ids []string) []string {
		out := ids[:0:0]
		for _, id := range ids {
			if _, ok := bases[id]; ok {
				out = append(out, id)
			} else {
				warn("%s: unknown segment %q ignored", path, id)
			}
		}
		return out
	}
	for i, line := range c.Layout.Lines {
		c.Layout.Lines[i] = known(fmt.Sprintf("layout.lines[%d]", i), line)
	}
	c.Layout.SingleLine = known("layout.single_line", c.Layout.SingleLine)
	// An empty layout (or JSON null) would print a blank status line with no hint why.
	if !slices.ContainsFunc(c.Layout.Lines, func(l []string) bool { return len(l) > 0 }) {
		warn("layout.lines: no segments (default kept)")
		c.Layout.Lines = d.Layout.Lines
	}
	if len(c.Layout.SingleLine) == 0 {
		warn("layout.single_line: no segments (default kept)")
		c.Layout.SingleLine = d.Layout.SingleLine
	}
	if c.Segments.Account.LabelFallback == nil { // null; an explicit [] means always "acct"
		warn("segments.account.label_fallback: null (default kept)")
		c.Segments.Account.LabelFallback = d.Segments.Account.LabelFallback
	}
	c.Layout.Padding = clampInt(&w, "layout.padding", c.Layout.Padding, 0, 20, d.Layout.Padding)
	c.Layout.SingleLineBelowColumns = clampInt(&w, "layout.single_line_below_columns", c.Layout.SingleLineBelowColumns, 0, 1000, d.Layout.SingleLineBelowColumns)

	for role, spec := range c.Colors.Palette {
		if !slices.Contains(PaletteRoles, role) {
			warn("colors.palette.%s: unknown role (known: %s)", role, strings.Join(PaletteRoles, ", "))
		} else if _, err := SGR(spec, false); err != nil {
			warn("colors.palette.%s: %v (default kept)", role, err)
			c.Colors.Palette[role] = d.Colors.Palette[role]
		}
	}
	for k, e := range c.Accounts {
		if _, err := BadgeSGR(e.Color); e.Color != "" && err != nil {
			warn("accounts.%s.color: %v (badge color derived from the id instead)", k, err)
			e.Color = ""
			c.Accounts[k] = e
		}
	}
	defBases := d.Segments.Bases()
	for id, b := range bases {
		if _, err := SGR(b.Style, false); err != nil {
			warn("segments.%s.style: %v (default kept)", id, err)
			b.Style = defBases[id].Style
		}
	}

	s := &c.Segments
	ds := &d.Segments
	s.Context.BarWidth = clampInt(&w, "segments.context.bar_width", s.Context.BarWidth, 1, 50, ds.Context.BarWidth)
	thresholds(&w, "segments.context.thresholds", &s.Context.Thresholds, ds.Context.Thresholds)
	for _, l := range []struct {
		id   string
		v, d *Limit
	}{{"five_hour", &s.FiveHour, &ds.FiveHour}, {"weekly", &s.Weekly.Limit, &ds.Weekly.Limit}} {
		thresholds(&w, "segments."+l.id+".thresholds", &l.v.Thresholds, l.d.Thresholds)
		if l.v.PaceThreshold <= 1 || l.v.PaceThreshold >= 2 {
			warn("segments.%s.pace_threshold: must be between 1 and 2 (default kept)", l.id)
			l.v.PaceThreshold = l.d.PaceThreshold
		}
	}
	for _, f := range []struct {
		path   string
		v      *float64
		hi, df float64
	}{
		{"segments.five_hour.min_elapsed_pct", &s.FiveHour.MinElapsedPct, 100, ds.FiveHour.MinElapsedPct},
		{"segments.five_hour.min_elapsed_minutes", &s.FiveHour.MinElapsedMinutes, 300, ds.FiveHour.MinElapsedMinutes},
		{"segments.five_hour.pin_above_pct", &s.FiveHour.PinAbovePct, 100, ds.FiveHour.PinAbovePct},
		{"segments.five_hour.usage_cache_max_age_minutes", &s.FiveHour.UsageCacheMaxAgeMinutes, 1e6, ds.FiveHour.UsageCacheMaxAgeMinutes},
		{"segments.weekly.min_elapsed_pct", &s.Weekly.MinElapsedPct, 100, ds.Weekly.MinElapsedPct},
		{"segments.weekly.min_elapsed_minutes", &s.Weekly.MinElapsedMinutes, 10080, ds.Weekly.MinElapsedMinutes},
		{"segments.weekly.pin_above_pct", &s.Weekly.PinAbovePct, 100, ds.Weekly.PinAbovePct},
		{"segments.weekly.usage_cache_max_age_minutes", &s.Weekly.UsageCacheMaxAgeMinutes, 1e6, ds.Weekly.UsageCacheMaxAgeMinutes},
		{"segments.weekly.scoped_min_pct", &s.Weekly.ScopedMinPct, 100, ds.Weekly.ScopedMinPct},
		{"segments.omc.stale_minutes", &s.OMC.StaleMinutes, 1e6, ds.OMC.StaleMinutes},
		{"segments.omc.agent_stale_minutes", &s.OMC.AgentStaleMinutes, 1e6, ds.OMC.AgentStaleMinutes},
		{"segments.cache.expiring_seconds", &s.Cache.ExpiringSeconds, 3600, ds.Cache.ExpiringSeconds},
	} {
		if *f.v < 0 || *f.v > f.hi {
			warn("%s: %g is outside 0..%g (default %g kept)", f.path, *f.v, f.hi, f.df)
			*f.v = f.df
		}
	}
	s.Cwd.MaxSegments = clampInt(&w, "segments.cwd.max_segments", s.Cwd.MaxSegments, 1, 20, ds.Cwd.MaxSegments)
	s.Git.CacheTTLSeconds = clampInt(&w, "segments.git.cache_ttl_seconds", s.Git.CacheTTLSeconds, 0, 3600, ds.Git.CacheTTLSeconds)
	s.Git.LockStaleSeconds = clampInt(&w, "segments.git.lock_stale_seconds", s.Git.LockStaleSeconds, 1, 3600, ds.Git.LockStaleSeconds)
	s.Git.RefreshTimeoutSec = clampInt(&w, "segments.git.refresh_timeout_seconds", s.Git.RefreshTimeoutSec, 1, 120, ds.Git.RefreshTimeoutSec)
	s.SessionName.MaxLength = clampInt(&w, "segments.session_name.max_length", s.SessionName.MaxLength, 1, 200, ds.SessionName.MaxLength)
	if s.Clock.Format == "" {
		s.Clock.Format = ds.Clock.Format
	}
	c.Relay.DialTimeoutMS = clampInt(&w, "relay.dial_timeout_ms", c.Relay.DialTimeoutMS, 1, 1000, d.Relay.DialTimeoutMS)
	c.Relay.WaitMS = clampInt(&w, "relay.wait_ms", c.Relay.WaitMS, 0, 1000, d.Relay.WaitMS)
	if c.Relay.Enabled {
		if _, err := c.Relay.CheckURL(); err != nil {
			warn("relay.url: %v (relay disabled)", err)
			c.Relay.Enabled = false
		}
	}
	sort.Strings(w) // map iteration order must not shuffle doctor output
	return w
}

// enums walks c and d in step and resets string values outside their `enum` tag.
func enums(v, d reflect.Value, path string) []string {
	var w []string
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		p := path
		if !f.Anonymous {
			p = strings.TrimPrefix(path+"."+jsonName(f), ".")
		}
		fv, dv := v.Field(i), d.Field(i)
		allowed := strings.Split(f.Tag.Get("enum"), ",")
		switch {
		case f.Type.Kind() == reflect.Struct:
			w = append(w, enums(fv, dv, p)...)
		case f.Tag.Get("enum") == "":
		case f.Type.Kind() == reflect.String && !slices.Contains(allowed, fv.String()):
			w = append(w, fmt.Sprintf("%s: %q is not one of %s (default %q kept)", p, fv.String(), strings.Join(allowed, ", "), dv.String()))
			fv.Set(dv)
		case f.Type.Kind() == reflect.Slice:
			for j := 0; j < fv.Len(); j++ {
				if s := fv.Index(j).String(); !slices.Contains(allowed, s) {
					w = append(w, fmt.Sprintf("%s: %q is not one of %s (default kept)", p, s, strings.Join(allowed, ", ")))
					fv.Set(dv)
					break
				}
			}
		}
	}
	return w
}

func clampInt(w *[]string, path string, v, lo, hi, def int) int {
	if v < lo || v > hi {
		*w = append(*w, fmt.Sprintf("%s: %d is outside %d..%d (default %d kept)", path, v, lo, hi, def))
		return def
	}
	return v
}

func thresholds(w *[]string, path string, v *[]float64, def []float64) {
	t := *v
	if len(t) < 1 || len(t) > 3 || !slices.IsSorted(t) {
		*w = append(*w, fmt.Sprintf("%s: want 1-3 ascending numbers (default kept)", path))
		*v = def
	}
}

// CheckURL accepts only http:// URLs, and only loopback hosts unless allow_remote is set.
func (r Relay) CheckURL() (*url.URL, error) {
	u, err := url.Parse(r.URL)
	if err != nil {
		return nil, err
	}
	if u.Scheme != "http" || u.Host == "" {
		return nil, fmt.Errorf("%q: only http://host[:port]/path is supported", r.URL)
	}
	if r.AllowRemote {
		return u, nil
	}
	h := u.Hostname()
	if ip := net.ParseIP(h); h != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return nil, fmt.Errorf("%q is not a loopback host; set relay.allow_remote to send elsewhere", h)
	}
	return u, nil
}

// Unknown lists keys and value types in a raw config that do not match the schema. Load already
// ignores them; doctor shows them.
func Unknown(data []byte) []string {
	var raw any
	if err := json.Unmarshal(data, &raw); err != nil {
		return []string{"not valid JSON: " + err.Error()}
	}
	var out []string
	walkRaw(raw, reflect.TypeOf(Config{}), "", &out)
	sort.Strings(out)
	return out
}

func walkRaw(raw any, t reflect.Type, path string, out *[]string) {
	bad := func(want string) {
		*out = append(*out, fmt.Sprintf("%s: expected %s", strings.TrimPrefix(path, "."), want))
	}
	if raw == nil {
		return
	}
	switch t.Kind() {
	case reflect.Struct:
		m, ok := raw.(map[string]any)
		if !ok {
			bad("object")
			return
		}
		fields := structFields(t)
		for k, v := range m {
			f, ok := fields[k]
			if !ok {
				*out = append(*out, fmt.Sprintf("%s: unknown key", strings.TrimPrefix(path+"."+k, ".")))
				continue
			}
			walkRaw(v, f.Type, path+"."+k, out)
		}
	case reflect.Map:
		m, ok := raw.(map[string]any)
		if !ok {
			bad("object")
			return
		}
		for k, v := range m {
			walkRaw(v, t.Elem(), path+"."+k, out)
		}
	case reflect.Slice:
		a, ok := raw.([]any)
		if !ok {
			bad("array")
			return
		}
		for i, v := range a {
			walkRaw(v, t.Elem(), path+"["+strconv.Itoa(i)+"]", out)
		}
	case reflect.String:
		if _, ok := raw.(string); !ok {
			bad("string")
		}
	case reflect.Bool:
		if _, ok := raw.(bool); !ok {
			bad("true or false")
		}
	case reflect.Int:
		if n, ok := raw.(float64); !ok || n != float64(int(n)) {
			bad("integer")
		}
	case reflect.Float64:
		if _, ok := raw.(float64); !ok {
			bad("number")
		}
	}
}

// structFields flattens embedded structs the way encoding/json does.
func structFields(t reflect.Type) map[string]reflect.StructField {
	out := map[string]reflect.StructField{}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.Anonymous {
			for k, v := range structFields(f.Type) {
				out[k] = v
			}
			continue
		}
		out[jsonName(f)] = f
	}
	return out
}
