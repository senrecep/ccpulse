package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestDefaultsAreValid(t *testing.T) {
	c := Default()
	if w := c.Validate(); len(w) > 0 {
		t.Errorf("default config has warnings: %v", w)
	}
	b, _ := c.JSON()
	if u := Unknown(b); len(u) > 0 {
		t.Errorf("default JSON does not match its own schema walk: %v", u)
	}
	if len(c.Segments.Bases()) != 17 {
		t.Errorf("want 17 segments, got %d", len(c.Segments.Bases()))
	}
}

func TestPartialMerge(t *testing.T) {
	c := Default()
	w := Parse(c, []byte(`{"icons":"ascii","colors":{"palette":{"warn":"#ffaa00"}},"segments":{"git":{"show_counts":false}},"accounts":{"u1":{"label":"work","color":"teal"}}}`))
	if len(w) > 0 {
		t.Fatal(w)
	}
	d := Default()
	if c.Icons != "ascii" || c.Colors.Palette["warn"] != "#ffaa00" || c.Colors.Palette["critical"] != d.Colors.Palette["critical"] {
		t.Errorf("palette merge: %+v", c.Colors.Palette)
	}
	if c.Segments.Git.ShowCounts || !c.Segments.Git.ShowAheadBehind || !c.Segments.Git.Enabled || c.Segments.Git.Priority != d.Segments.Git.Priority {
		t.Errorf("segment merge: %+v", c.Segments.Git)
	}
	if !slices.Equal(c.Layout.Lines[0], d.Layout.Lines[0]) || c.Accounts["u1"].Label != "work" {
		t.Errorf("untouched keys changed")
	}
	// Slices replace instead of merging.
	Parse(c, []byte(`{"layout":{"lines":[["model"]]}}`))
	if len(c.Layout.Lines) != 1 || len(c.Layout.Lines[0]) != 1 {
		t.Errorf("lines: %v", c.Layout.Lines)
	}
}

func TestInvalidValuesFallBack(t *testing.T) {
	cases := map[string]func(c *Config) bool{
		`{`:                 func(c *Config) bool { return c.Icons == "nerd" },
		`{"icons":"emoji"}`: func(c *Config) bool { return c.Icons == "nerd" },
		`{"segments":{"cost":{"mode":"sometimes"}}}`:               func(c *Config) bool { return c.Segments.Cost.Mode == "auto" },
		`{"segments":{"context":{"thresholds":[90,10]}}}`:          func(c *Config) bool { return slices.Equal(c.Segments.Context.Thresholds, []float64{50, 70, 85}) },
		`{"segments":{"context":{"bar_width":0}}}`:                 func(c *Config) bool { return c.Segments.Context.BarWidth == 10 },
		`{"segments":{"five_hour":{"pace_threshold":3}}}`:          func(c *Config) bool { return c.Segments.FiveHour.PaceThreshold == 1.15 },
		`{"colors":{"palette":{"warn":"chartreuse"}}}`:             func(c *Config) bool { return c.Colors.Palette["warn"] == "yellow" },
		`{"segments":{"model":{"style":"blinking"}}}`:              func(c *Config) bool { return c.Segments.Model.Style == "" },
		`{"layout":{"lines":[["nope","model"]]}}`:                  func(c *Config) bool { return slices.Equal(c.Layout.Lines[0], []string{"model"}) },
		`{"relay":{"enabled":true,"url":"http://example.test/x"}}`: func(c *Config) bool { return !c.Relay.Enabled },
		`{"relay":{"enabled":true,"url":"https://127.0.0.1/x"}}`:   func(c *Config) bool { return !c.Relay.Enabled },
		`{"accounts":{"u":{"label":"x","color":"plaid"}}}`:         func(c *Config) bool { return c.Accounts["u"].Color == "" },
		`{"segments":{"git":{"cache_ttl_seconds":-1}}}`:            func(c *Config) bool { return c.Segments.Git.CacheTTLSeconds == 5 },
		`{"layout":{"lines":null}}`:                                func(c *Config) bool { return len(c.Layout.Lines) == 2 },
		`{"layout":{"lines":[[]],"single_line":null}}`:             func(c *Config) bool { return len(c.Layout.Lines) == 2 && len(c.Layout.SingleLine) == 4 },
		`{"segments":{"account":{"label_fallback":null}}}`:         func(c *Config) bool { return len(c.Segments.Account.LabelFallback) == 3 },
		`{"segments":{"five_hour":{"usage_cache_max_age_minutes":-5}}}`: func(c *Config) bool {
			return c.Segments.FiveHour.UsageCacheMaxAgeMinutes == 15
		},
		`{"segments":{"weekly":{"pin_above_pct":150}}}`: func(c *Config) bool { return c.Segments.Weekly.PinAbovePct == 0 },
		// A type error inside a list must not leave the default list's values at the bad index.
		`{"layout":{"lines":[["model",5,"context"]]}}`: func(c *Config) bool {
			return len(c.Layout.Lines) == 1 && slices.Equal(c.Layout.Lines[0], []string{"model", "context"})
		},
		`{"segments":{"model":{"priority":"high"},"cwd":{"path_style":"basename"}}}`: func(c *Config) bool {
			return c.Segments.Model.Priority == 70 && c.Segments.Cwd.PathStyle == "basename"
		},
	}
	for js, ok := range cases {
		c := Default()
		w := Parse(c, []byte(js))
		if len(w) == 0 {
			t.Errorf("%s: no warning", js)
		}
		if !ok(c) {
			t.Errorf("%s: bad value kept", js)
		}
	}
	if w := Parse(Default(), []byte(`{"relay":{"enabled":true,"allow_remote":true,"url":"http://example.test/x"}}`)); len(w) > 0 {
		t.Errorf("allow_remote: %v", w)
	}
}

func TestUnknown(t *testing.T) {
	got := Unknown([]byte(`{"colours":true,"segments":{"git":{"show_count":true,"enabled":"yes"}},"layout":{"lines":[["a",1]]}}`))
	want := []string{"colours: unknown key", "layout.lines[0][1]: expected string", "segments.git.enabled: expected true or false", "segments.git.show_count: unknown key"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

func TestPath(t *testing.T) {
	t.Setenv("CCPULSE_CONFIG", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "/h")
	if p := Path(""); p != filepath.Join("/h", ".config", "ccpulse", "config.json") {
		t.Errorf("home: %s", p)
	}
	t.Setenv("XDG_CONFIG_HOME", "/x")
	if p := Path(""); p != "/x/ccpulse/config.json" {
		t.Errorf("xdg: %s", p)
	}
	t.Setenv("CCPULSE_CONFIG", "/e.json")
	if p := Path(""); p != "/e.json" {
		t.Errorf("env: %s", p)
	}
	if p := Path("/f.json"); p != "/f.json" {
		t.Errorf("flag: %s", p)
	}
	if c, w := Load(filepath.Join(t.TempDir(), "missing.json")); len(w) > 0 || c.Icons != "nerd" {
		t.Errorf("missing file: %v", w)
	}
}

func TestSGR(t *testing.T) {
	cases := map[string]string{"bold red": "1;31", "bright_white": "97", "208": "38;5;208", "#ff0000": "38;2;255;0;0", "bg:blue": "44", "dim italic": "2;3", "": ""}
	for in, want := range cases {
		if got, err := SGR(in, false); err != nil || got != want {
			t.Errorf("%q: got %q %v want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"#12", "256", "neon", "bg:"} {
		if _, err := SGR(bad, false); err == nil {
			t.Errorf("%q: want error", bad)
		}
	}
}

// golden compares generated files with the repo copies; UPDATE=1 rewrites them.
func golden(t *testing.T, path string, got []byte) {
	t.Helper()
	if os.Getenv("UPDATE") != "" {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil || string(want) != string(got) {
		t.Errorf("%s is out of date; run UPDATE=1 go test ./internal/config", path)
	}
}

func TestGoldenFiles(t *testing.T) {
	s, err := Schema()
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "../../schema/config.schema.json", s)
	c := Default()
	c.Schema = SchemaURL
	b, _ := c.JSON()
	golden(t, "../../examples/config.default.json", b)

	// Hand-written examples must load cleanly.
	files, _ := filepath.Glob("../../examples/*.json")
	if len(files) < 3 {
		t.Fatalf("want at least 3 examples, got %d", len(files))
	}
	for _, f := range files {
		data, _ := os.ReadFile(f)
		c := Default()
		if w := append(Parse(c, data), Unknown(data)...); len(w) > 0 {
			t.Errorf("%s: %s", f, strings.Join(w, "; "))
		}
	}
}
