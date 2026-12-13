// Package config defines ccpulse's JSON config: schema structs, built-in defaults, loading and validation.
//
// A config file only needs the keys it changes: it is decoded on top of Default(), so structs merge
// field by field, maps add or replace entries, and lists replace the default list.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
)

// SchemaURL is written as "$schema" by `ccpulse init` so editors can autocomplete keys.
const SchemaURL = "https://raw.githubusercontent.com/senrecep/ccpulse/main/schema/config.schema.json"

type Config struct {
	Schema   string                  `json:"$schema,omitempty" doc:"JSON Schema URL for editor autocomplete. Ignored by ccpulse."`
	Layout   Layout                  `json:"layout"`
	Icons    string                  `json:"icons" enum:"nerd,ascii,none" doc:"Icon set: Nerd Font glyphs, plain ASCII labels, or no icons. Env CCPULSE_ICONS overrides."`
	Colors   Colors                  `json:"colors"`
	Privacy  Privacy                 `json:"privacy"`
	Accounts map[string]AccountEntry `json:"accounts" doc:"Per-account label and badge color, keyed by oauthAccount.accountUuid or organizationUuid (see ccpulse doctor)."`
	Segments Segments                `json:"segments"`
	Relay    Relay                   `json:"relay"`
}

type Layout struct {
	Lines                  [][]string `json:"lines" doc:"Segment ids per output line, in display order."`
	SingleLineBelowColumns int        `json:"single_line_below_columns" doc:"Below this terminal width only single_line is rendered."`
	SingleLine             []string   `json:"single_line" doc:"Segment ids for narrow terminals."`
	Separator              string     `json:"separator" doc:"Text between segments."`
	Padding                int        `json:"padding" doc:"Spaces added before each line (counted in the width budget)."`
}

type Colors struct {
	Enabled bool              `json:"enabled" doc:"Emit ANSI colors. A non-empty NO_COLOR in the environment turns colors off."`
	Palette map[string]string `json:"palette" doc:"Theme roles (muted, good, warn, high, critical, accent, separator) to color specs: named ANSI (red, bright_blue), 0-255, #rrggbb, plus bold/dim/italic/underline and bg:<color>."`
}

type Privacy struct {
	Enabled         bool `json:"enabled" doc:"Private mode for screen sharing. Env CCPULSE_PRIVATE=1 forces it on. The hide_* flags apply only in private mode."`
	HideEmailDomain bool `json:"hide_email_domain" doc:"Show 'acct' instead of a masked email such as j***@example.com."`
	HideOrg         bool `json:"hide_org" doc:"Show 'acct' instead of a label taken from the CLAUDE_CONFIG_DIR name, which often names an employer or client."`
	HidePaths       bool `json:"hide_paths" doc:"Show only the last directory name in cwd."`
	HideLinks       bool `json:"hide_links" doc:"Do not emit OSC 8 hyperlinks (file paths, PR URLs)."`
}

type AccountEntry struct {
	Label string `json:"label" doc:"Text shown in the account badge."`
	Color string `json:"color" doc:"Badge background: blue, purple, green, red, orange, cyan, magenta, yellow, gray, teal, 0-255 or #rrggbb."`
}

// Base holds the options every segment has.
type Base struct {
	Enabled  bool   `json:"enabled" doc:"Render this segment when it appears in the layout."`
	Icon     string `json:"icon" doc:"Icon override. Empty uses the icon set; \"none\" removes it."`
	Style    string `json:"style" doc:"Color spec for the segment's plain text (threshold colors still apply to values)."`
	Priority int    `json:"priority" doc:"Width pressure order: lower priorities shrink and hide first. 100 or more is never hidden."`
}

type Segments struct {
	Account     Account     `json:"account"`
	Model       Model       `json:"model"`
	Context     Context     `json:"context"`
	FiveHour    Limit       `json:"five_hour"`
	Weekly      Weekly      `json:"weekly"`
	Cost        Cost        `json:"cost"`
	Cwd         Cwd         `json:"cwd"`
	Git         Git         `json:"git"`
	OMC         OMC         `json:"omc"`
	Cache       Cache       `json:"cache"`
	Session     Session     `json:"session"`
	PR          PR          `json:"pr"`
	Vim         Base        `json:"vim"`
	OutputStyle OutputStyle `json:"output_style"`
	SessionName SessionName `json:"session_name"`
	Clock       Clock       `json:"clock"`
	Version     Base        `json:"version"`
}

type Account struct {
	Base
	LabelFallback []string `json:"label_fallback" enum:"map,config_dir,masked_email" doc:"Label sources tried in order: the accounts map, basename of CLAUDE_CONFIG_DIR, masked email."`
	ShowPlan      bool     `json:"show_plan" doc:"Show the subscription plan (Pro, Max5x, Team·5x, ...)."`
	ShowAuth      bool     `json:"show_auth" doc:"Show the provider for non-subscription auth (API, bedrock, vertex, foundry, gateway)."`
}

type Model struct {
	Base
	ShortNames   map[string]string `json:"short_names" doc:"Display name (without the 'Claude ' prefix) to replacement text."`
	ShowEffort   bool              `json:"show_effort" doc:"Append ·effort (low, med, high, xhigh, max)."`
	ShowThinking bool              `json:"show_thinking" doc:"Append +T when extended thinking is on."`
	ShowFast     bool              `json:"show_fast" doc:"Append » in fast mode."`
	Show1M       bool              `json:"show_1m" doc:"Append 1M for 1M-token context windows."`
}

type Context struct {
	Base
	Bar        bool      `json:"bar" doc:"Draw a bar before the percentage."`
	BarWidth   int       `json:"bar_width" doc:"Bar cells."`
	Thresholds []float64 `json:"thresholds" doc:"1-3 ascending percentages where warn / high / critical colors start (with fewer values the last is critical)."`
	Metric     string    `json:"metric" enum:"auto_compact,full_window" doc:"auto_compact: Claude Code's used_percentage (measured against the auto-compact window). full_window: total_input_tokens / context_window_size."`
}

type Limit struct {
	Base
	Label                   string    `json:"label" doc:"Text before the percentage."`
	ShowReset               bool      `json:"show_reset" doc:"Show time until the window resets."`
	ShowPace                bool      `json:"show_pace" doc:"Show ▲ / ▼ when usage runs ahead of / behind the clock."`
	ShowETA                 bool      `json:"show_eta" doc:"When ahead of pace, show the time until 100% at the current rate."`
	PaceThreshold           float64   `json:"pace_threshold" doc:"used%/elapsed% ratio that counts as ahead; 2 minus this counts as behind."`
	MinElapsedPct           float64   `json:"min_elapsed_pct" doc:"No pace before this share of the window has passed."`
	MinElapsedMinutes       float64   `json:"min_elapsed_minutes" doc:"No pace before this many minutes have passed."`
	Thresholds              []float64 `json:"thresholds" doc:"1-3 ascending usage percentages for warn / high / critical colors."`
	PinAbovePct             float64   `json:"pin_above_pct" doc:"Never hide this segment when usage is at or above this percentage. 0 turns pinning off."`
	UseUsageCache           bool      `json:"use_usage_cache" doc:"When stdin has no rate_limits, fall back to ~/.claude.json cachedUsageUtilization (shown with ~)."`
	UsageCacheMaxAgeMinutes float64   `json:"usage_cache_max_age_minutes" doc:"Ignore the usage cache when older than this."`
}

type Weekly struct {
	Limit
	ShowScopedModels bool    `json:"show_scoped_models" doc:"Append per-model weekly limits from the usage cache, e.g. · Opus 63%."`
	ScopedMinPct     float64 `json:"scoped_min_pct" doc:"Only show per-model limits at or above this percentage."`
}

type Cost struct {
	Base
	Mode     string `json:"mode" enum:"auto,always,never" doc:"auto shows cost only for non-subscription auth."`
	ShowRate bool   `json:"show_rate" doc:"Append $/h after the first minute."`
}

type Cwd struct {
	Base
	PathStyle   string `json:"path_style" enum:"repo_relative,basename,full,short" doc:"repo_relative: path inside the git repo (short outside one). short: ~/…/last N dirs. full: ~-abbreviated full path."`
	MaxSegments int    `json:"max_segments" doc:"Directories kept by the short style."`
	OSC8        bool   `json:"osc8" doc:"Make the path a clickable file:// link."`
}

type Git struct {
	Base
	ShowCounts        bool `json:"show_counts" doc:"Show ●modified and +untracked counts."`
	ShowAheadBehind   bool `json:"show_ahead_behind" doc:"Show ↑ahead ↓behind."`
	ShowWorktree      bool `json:"show_worktree" doc:"Show wt:<name> inside a Claude Code worktree."`
	CacheTTLSeconds   int  `json:"cache_ttl_seconds" doc:"Refresh git status in the background when the cache is older than this."`
	LockStaleSeconds  int  `json:"lock_stale_seconds" doc:"Reclaim a refresh lock left behind by a crashed refresh after this long."`
	RefreshTimeoutSec int  `json:"refresh_timeout_seconds" doc:"Kill a background git status that runs longer than this."`
}

type OMC struct {
	Base
	StaleMinutes      float64  `json:"stale_minutes" doc:"Ignore mode state files not written for this long."`
	AgentStaleMinutes float64  `json:"agent_stale_minutes" doc:"Ignore the subagent tracking file when older than this."`
	StateDirs         []string `json:"state_dirs" doc:"Extra .omc roots to search (each containing state/sessions/<id>)."`
	Modes             []string `json:"modes" doc:"Mode names to look for (<mode>-state.json)."`
}

type Cache struct {
	Base
	ShowWhen        string  `json:"show_when" enum:"cold_or_expiring,always,never" doc:"When to show prompt cache state."`
	ExpiringSeconds float64 `json:"expiring_seconds" doc:"A warm cache counts as expiring with less than this left."`
}

type Session struct {
	Base
	ShowDuration bool `json:"show_duration" doc:"Session wall time."`
	ShowLines    bool `json:"show_lines" doc:"Lines added / removed."`
}

type PR struct {
	Base
	ShowState bool `json:"show_state" doc:"Append the review state."`
	OSC8      bool `json:"osc8" doc:"Link the PR number to its URL."`
}

type OutputStyle struct {
	Base
	HideDefault bool `json:"hide_default" doc:"Hide when the style is \"default\"."`
}

type SessionName struct {
	Base
	MaxLength int `json:"max_length" doc:"Cut longer names with …."`
}

type Clock struct {
	Base
	Format string `json:"format" doc:"Go time layout, e.g. 15:04 or 3:04PM."`
}

type Relay struct {
	Enabled       bool              `json:"enabled" doc:"POST selected payload fields to a local HTTP endpoint on each change."`
	URL           string            `json:"url" doc:"http:// URL. Only loopback hosts unless allow_remote is true."`
	AllowRemote   bool              `json:"allow_remote" doc:"Allow non-loopback hosts (plain HTTP, no TLS)."`
	QueryFromEnv  map[string]string `json:"query_from_env" doc:"Query parameter to environment variable; added only when the variable is set."`
	Fields        []string          `json:"fields" doc:"Dotted stdin paths to send; the body key is the last path element. Nothing is sent while any field is missing."`
	Extra         map[string]any    `json:"extra" doc:"Constant keys added to the body."`
	DialTimeoutMS int               `json:"dial_timeout_ms" doc:"TCP connect timeout."`
	WaitMS        int               `json:"wait_ms" doc:"How long to give the server to read the request before moving on."`
	Dedupe        bool              `json:"dedupe" doc:"Send only when the field values changed for this session."`
}

func on(b bool, icon string, prio int) Base { return Base{Enabled: b, Icon: icon, Priority: prio} }

// Default returns a fresh copy of the built-in config.
func Default() *Config {
	limit := func(label string, prio int, pin float64) Limit {
		return Limit{Base: on(true, "", prio), Label: label, ShowReset: true, ShowPace: true, ShowETA: true, PaceThreshold: 1.15,
			MinElapsedPct: 10, MinElapsedMinutes: 15, Thresholds: []float64{90}, PinAbovePct: pin, UseUsageCache: true, UsageCacheMaxAgeMinutes: 15}
	}
	return &Config{
		Layout: Layout{
			Lines: [][]string{
				{"account", "model", "context", "five_hour", "weekly", "cost"},
				{"cwd", "git", "omc", "cache", "session", "pr", "vim", "output_style", "session_name", "clock", "version"},
			},
			SingleLineBelowColumns: 60,
			SingleLine:             []string{"account", "model", "context", "five_hour"},
			Separator:              " │ ",
		},
		Icons: "nerd",
		Colors: Colors{Enabled: true, Palette: map[string]string{
			"muted": "dim", "good": "green", "warn": "yellow", "high": "208", "critical": "bold red", "accent": "cyan", "separator": "dim",
		}},
		Privacy:  Privacy{HideEmailDomain: true, HideOrg: true, HidePaths: true, HideLinks: true},
		Accounts: map[string]AccountEntry{},
		Segments: Segments{
			Account:     Account{Base: Base{Enabled: true, Style: "bold bright_white", Priority: 100}, LabelFallback: []string{"map", "config_dir", "masked_email"}, ShowPlan: true, ShowAuth: true},
			Model:       Model{Base: on(true, "", 70), ShortNames: map[string]string{}, ShowEffort: true, ShowThinking: true, ShowFast: true, Show1M: true},
			Context:     Context{Base: on(true, "", 100), Bar: true, BarWidth: 10, Thresholds: []float64{50, 70, 85}, Metric: "auto_compact"},
			FiveHour:    limit("5h", 60, 70),
			Weekly:      Weekly{Limit: limit("wk", 50, 0), ShowScopedModels: true, ScopedMinPct: 50},
			Cost:        Cost{Base: on(true, "", 40), Mode: "auto", ShowRate: true},
			Cwd:         Cwd{Base: on(true, "", 65), PathStyle: "repo_relative", MaxSegments: 2, OSC8: true},
			Git:         Git{Base: on(true, "", 55), ShowCounts: true, ShowAheadBehind: true, ShowWorktree: true, CacheTTLSeconds: 5, LockStaleSeconds: 10, RefreshTimeoutSec: 8},
			OMC:         OMC{Base: on(true, "", 30), StaleMinutes: 30, AgentStaleMinutes: 120, StateDirs: []string{}, Modes: []string{"autopilot", "ralph", "ultragoal", "team", "ultrawork", "ralplan", "autoresearch", "deep-interview", "self-improve", "ultraqa"}},
			Cache:       Cache{Base: on(true, "", 10), ShowWhen: "cold_or_expiring", ExpiringSeconds: 60},
			Session:     Session{Base: on(false, "", 22), ShowDuration: true, ShowLines: true},
			PR:          PR{Base: on(false, "", 24), ShowState: true, OSC8: true},
			Vim:         on(false, "", 20),
			OutputStyle: OutputStyle{Base: on(false, "", 16), HideDefault: true},
			SessionName: SessionName{Base: on(false, "", 18), MaxLength: 30},
			Clock:       Clock{Base: on(false, "", 14), Format: "15:04"},
			Version:     on(false, "", 12),
		},
		Relay: Relay{
			URL:           "http://127.0.0.1:56747/chirp/hook/notification",
			QueryFromEnv:  map[string]string{"chirp_session_id": "CHIRP_NOTIFICATION_ID"},
			Fields:        []string{"session_id", "context_window.context_window_size"},
			Extra:         map[string]any{"hook_type": "StatusLine"},
			DialTimeoutMS: 15,
			WaitMS:        20,
			Dedupe:        true,
		},
	}
}

// Path resolves the config file: flag > $CCPULSE_CONFIG > $XDG_CONFIG_HOME/ccpulse/config.json > ~/.config/ccpulse/config.json.
func Path(flag string) string {
	if flag != "" {
		return flag
	}
	if p := os.Getenv("CCPULSE_CONFIG"); p != "" {
		return p
	}
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "ccpulse", "config.json")
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".config", "ccpulse", "config.json")
}

// Load reads path over the defaults. It never fails: problems come back as warnings and the
// affected keys keep their defaults. A missing file is not a warning.
func Load(path string) (*Config, []string) {
	c := Default()
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return c, c.Validate()
	}
	if err != nil {
		return c, append([]string{err.Error()}, c.Validate()...)
	}
	return c, Parse(c, data)
}

// Parse decodes data on top of c and validates the result.
func Parse(c *Config, data []byte) []string {
	var warns []string
	if err := json.Unmarshal(data, c); err != nil {
		var te *json.UnmarshalTypeError
		if !errors.As(err, &te) {
			// Syntax error: nothing usable was decoded reliably, start over from defaults.
			*c = *Default()
			return append([]string{"config is not valid JSON, using defaults: " + err.Error()}, c.Validate()...)
		}
		// Type errors skip only the bad value; the rest of the file still applies. Doctor lists them all.
		warns = append(warns, fmt.Sprintf("%s: expected %s, got %s (default kept)", te.Field, te.Type, te.Value))
		// encoding/json reuses a default list's backing array and leaves skipped elements holding the
		// default's values, so decode again with every list the file sets emptied first.
		var raw any
		json.Unmarshal(data, &raw)
		*c = *Default()
		clearLists(raw, reflect.ValueOf(c).Elem())
		json.Unmarshal(data, c)
	}
	return append(warns, c.Validate()...)
}

// clearLists sets every slice field that raw (the same JSON decoded into any) sets to nil.
func clearLists(raw any, v reflect.Value) {
	m, ok := raw.(map[string]any)
	if !ok {
		return
	}
	for i := 0; i < v.NumField(); i++ {
		f, fv := v.Type().Field(i), v.Field(i)
		if f.Anonymous {
			clearLists(raw, fv)
			continue
		}
		sub, ok := m[jsonName(f)]
		switch {
		case !ok:
		case f.Type.Kind() == reflect.Slice:
			fv.SetZero()
		case f.Type.Kind() == reflect.Struct:
			clearLists(sub, fv)
		}
	}
}

// Bases maps every segment id to its shared options.
func (s *Segments) Bases() map[string]*Base {
	out := make(map[string]*Base, 17)
	v := reflect.ValueOf(s).Elem()
	for i := 0; i < v.NumField(); i++ {
		out[jsonName(v.Type().Field(i))] = findBase(v.Field(i))
	}
	return out
}

func findBase(v reflect.Value) *Base {
	if b, ok := v.Addr().Interface().(*Base); ok {
		return b
	}
	return findBase(v.Field(0)) // Base (or a struct embedding it) is always the first field
}

func jsonName(f reflect.StructField) string {
	name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
	return name
}
