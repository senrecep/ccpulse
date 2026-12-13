package render

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/senrecep/ccpulse/internal/config"
	"github.com/senrecep/ccpulse/internal/gitinfo"
	"github.com/senrecep/ccpulse/internal/input"
)

var cleanEnv = []string{"CLAUDE_CONFIG_DIR", "CCPULSE_PRIVATE", "CCPULSE_ICONS", "CCPULSE_CONFIG", "NO_COLOR", "COLUMNS",
	"CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY", "ANTHROPIC_BASE_URL", "ANTHROPIC_AUTH_TOKEN"}

func TestMain(m *testing.M) {
	gitinfo.Spawn = false
	tmp, _ := os.MkdirTemp("", "ccpulse-test")
	for _, k := range cleanEnv {
		os.Unsetenv(k)
	}
	os.Setenv("HOME", tmp) // keep the real ~/.claude.json and ~/.omc out of tests
	os.Setenv("TMPDIR", tmp)
	code := m.Run()
	os.RemoveAll(tmp)
	os.Exit(code)
}

func fixtures(t *testing.T) map[string][]byte {
	t.Helper()
	files, _ := filepath.Glob("../../testdata/fixtures/*.json")
	if len(files) < 8 {
		t.Fatalf("want 8 fixtures, got %d", len(files))
	}
	out := map[string][]byte{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		out[strings.TrimSuffix(filepath.Base(f), ".json")] = b
	}
	return out
}

func cfgFrom(t *testing.T, js string) *config.Config {
	t.Helper()
	c := config.Default()
	if js != "" {
		if w := config.Parse(c, []byte(js)); len(w) > 0 {
			t.Fatalf("config warnings: %v", w)
		}
	} else {
		c.Validate()
	}
	return c
}

func renderAt(t *testing.T, data []byte, cols int, cfg *config.Config) string {
	t.Helper()
	t.Setenv("COLUMNS", fmt.Sprint(cols))
	in, err := input.Decode(data)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	return Safe(in, cfg)
}

func plainAt(t *testing.T, data []byte, cols int, cfg *config.Config) string {
	return Strip(renderAt(t, data, cols, cfg))
}

func TestLimitText(t *testing.T) {
	reset := time.Unix(1_800_000_000, 0)
	at := func(el time.Duration) float64 { return float64(reset.Add(-5 * time.Hour).Add(el).Unix()) }
	payload := func(pct float64, now float64) []byte {
		b, _ := json.Marshal(map[string]any{"_now": now, "_account": map[string]any{},
			"rate_limits": map[string]any{"five_hour": map[string]any{"used_percentage": pct, "resets_at": reset.Unix()}}})
		return b
	}
	cfg := cfgFrom(t, "")
	if got := plainAt(t, payload(30, at(5*time.Minute)), 140, cfg); strings.ContainsAny(got, "▲▼→") {
		t.Errorf("early window shows pace: %q", got)
	}
	if got := plainAt(t, payload(80, at(150*time.Minute)), 140, cfg); !strings.Contains(got, "5h 80% ▲ →100% 37m · 2h30m") {
		t.Errorf("want ▲ and ETA, got %q", got)
	}
	off := cfgFrom(t, `{"segments":{"five_hour":{"label":"5H","show_pace":false,"show_eta":false,"show_reset":false}}}`)
	if got := plainAt(t, payload(80, at(150*time.Minute)), 140, off); !strings.Contains(got, "5H 80%") || strings.ContainsAny(got, "▲→") || strings.Contains(got, "2h30m") {
		t.Errorf("pace/eta/reset not hidden: %q", got)
	}
}

func TestWidthTruncation(t *testing.T) {
	cfg := cfgFrom(t, "")
	for name, data := range fixtures(t) {
		for _, cols := range []int{40, 58, 90, 140} {
			out := renderAt(t, data, cols, cfg)
			lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
			if cols < 60 && len(lines) != 1 {
				t.Errorf("%s@%d: want 1 line, got %d", name, cols, len(lines))
			}
			for _, l := range lines {
				if w := Width(l); w > cols-4 {
					t.Errorf("%s@%d: width %d > %d: %q", name, cols, w, cols-4, Strip(l))
				}
			}
			plain := Strip(out)
			if name == "near-limit" && cols >= 58 {
				for _, want := range []string{"88%", "j***@", "5h 91%"} {
					if !strings.Contains(plain, want) {
						t.Errorf("%s@%d dropped %q: %q", name, cols, want, plain)
					}
				}
			}
		}
	}
	// Width pressure drops the plan and the context bar before cutting the email down to "d***@…".
	if out := plainAt(t, fixtures(t)["normal"], 90, cfg); !strings.Contains(out, "d***@example-corp.test") || strings.Contains(out, "Team") {
		t.Errorf("normal@90 lost the account: %q", out)
	}
	if got := Truncate("\x1b[31mabcdefgh\x1b[0m", 5); Width(got) != 5 || !strings.HasSuffix(Strip(got), "abcd…") {
		t.Errorf("truncate: %q", got)
	}
	if w := Width("🚀✅⚡🪄"); w != 8 {
		t.Errorf("emoji width: %d", w)
	}
	repo := filepath.Join(t.TempDir(), "🚀✅repo")
	os.MkdirAll(filepath.Join(repo, ".git"), 0o755)
	os.WriteFile(filepath.Join(repo, ".git", "HEAD"), []byte("ref: refs/heads/rocket/🚀🚀🚀🚀🚀🚀🚀🚀🚀🚀✅✅✅✅✅-launch-plan-for-the-quarter\n"), 0o644)
	emo, _ := json.Marshal(map[string]any{"_account": map[string]any{}, "model": map[string]any{"display_name": "Opus"}, "worktree": map[string]any{"name": "⚡⚡⚡⚡⚡wt"}, "workspace": map[string]any{"current_dir": repo}})
	for _, cols := range []int{58, 70, 90} {
		for _, l := range strings.Split(strings.TrimSuffix(renderAt(t, emo, cols, cfg), "\n"), "\n") {
			if w := Width(l); w > cols-4 {
				t.Errorf("emoji@%d: width %d: %q", cols, w, Strip(l))
			}
		}
	}
	if Width("󰍛 ▕█▌░▏ 中") != 10 {
		t.Errorf("width of glyphs: %d", Width("󰍛 ▕█▌░▏ 中"))
	}
}

// The full address must not appear under any combination of privacy settings, columns or labels.
func TestEmailNeverPrinted(t *testing.T) {
	configs := []string{
		"",
		`{"privacy":{"enabled":true}}`,
		`{"privacy":{"enabled":true,"hide_email_domain":false,"hide_org":false,"hide_paths":false,"hide_links":false}}`,
		`{"segments":{"account":{"label_fallback":["masked_email"]}}}`,
		`{"colors":{"enabled":false},"icons":"none"}`,
		`{"accounts":{"00000000-0000-4000-8000-000000000001":{"label":"dev.user@example-corp.test"}}}`,
		`{"segments":{"account":{"label_fallback":[]}}}`,
	}
	for name, data := range fixtures(t) {
		var raw struct {
			Account struct {
				OAuth *struct {
					Email string `json:"emailAddress"`
				} `json:"oauthAccount"`
			} `json:"_account"`
		}
		json.Unmarshal(data, &raw)
		email, domain := "", ""
		if o := raw.Account.OAuth; o != nil {
			email = o.Email
			domain = email[strings.IndexByte(email, '@')+1:]
		}
		for _, js := range configs {
			for _, env := range []string{"", "1"} {
				t.Setenv("CCPULSE_PRIVATE", env)
				cfg := cfgFrom(t, js)
				private := env == "1" || cfg.Privacy.Enabled
				for _, cols := range []int{58, 90, 140} {
					out := renderAt(t, data, cols, cfg)
					if email != "" && strings.Contains(out, email) {
						t.Errorf("%s@%d cfg=%s env=%q: full email printed", name, cols, js, env)
					}
					if private && cfg.Privacy.HideEmailDomain && domain != "" && strings.Contains(out, domain) {
						t.Errorf("%s@%d cfg=%s: domain printed in private mode", name, cols, js)
					}
					if private && cfg.Privacy.HideLinks && strings.Contains(out, "\x1b]8;;") {
						t.Errorf("%s@%d cfg=%s: OSC 8 link in private mode", name, cols, js)
					}
				}
			}
		}
	}
	// Free text holding the email (any case, cut short) is masked before it is cut.
	full := fixtures(t)["full"]
	for _, name := range []string{"dev.user@example-corp.test", "Dev.User@Example-Corp.TEST"} {
		data := bytes.Replace(full, []byte(`"refactor auth flow"`), []byte(`"`+name+`"`), 1)
		cfg := cfgFrom(t, `{"segments":{"session_name":{"enabled":true,"max_length":20}}}`)
		if out := strings.ToLower(plainAt(t, data, 400, cfg)); strings.Contains(out, "dev.user@") || strings.Contains(out, "v.user@example") {
			t.Errorf("session_name %q leaked: %q", name, out)
		}
	}
	for _, private := range []string{"", "1"} {
		t.Setenv("CCPULSE_PRIVATE", private)
		t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(t.TempDir(), "me@corp.example"))
		cfg := cfgFrom(t, `{"segments":{"account":{"label_fallback":["config_dir"]}}}`)
		out := renderAt(t, []byte(`{"model":{"display_name":"Opus"}}`), 140, cfg)
		if strings.Contains(out, "me@corp.example") || (private == "1" && strings.Contains(out, "corp.example")) {
			t.Errorf("private=%q: email-shaped CLAUDE_CONFIG_DIR leaked: %q", private, Strip(out))
		}
	}
}

func TestNullSafety(t *testing.T) {
	cfg := cfgFrom(t, "")
	all := allOn(t)
	for _, data := range []string{`{}`, `null`, `{"model":null,"context_window":{"used_percentage":null,"context_window_size":null},"rate_limits":{"five_hour":null},"cost":{"total_cost_usd":null},"prompt_cache":{"expires_at":null},"workspace":null,"pr":{"number":null},"vim":null}`} {
		in, err := input.Decode([]byte(data))
		if err != nil {
			t.Fatalf("%s: %v", data, err)
		}
		for _, c := range []*config.Config{cfg, all} {
			out := Safe(in, c)
			if out == "" || strings.Contains(out, "null") || strings.Contains(out, "<nil>") || strings.Contains(out, "NaN") {
				t.Errorf("%s -> %q", data, out)
			}
		}
	}
	// Wrong types take the Minimal path instead of rendering zero values.
	for _, data := range []string{`{"model":{"display_name":123},"effort":"high","rate_limits":[]}`,
		`{"context_window":{"used_percentage":"88"}}`, `{"rate_limits":{"seven_day":{"used_percentage":"50"}}}`,
		`{"rate_limits":[],"cost":{"total_cost_usd":2}}`, "not json"} {
		in, err := input.Decode([]byte(data))
		if err == nil {
			t.Errorf("%s: want decode error", data)
		}
		if out := Minimal(in, cfg); strings.Contains(out, "0%") || strings.TrimSpace(out) == "" || strings.Contains(out, "\x1b") {
			t.Errorf("%s -> %q", data, out)
		}
	}
}

func TestCostAndUsageCache(t *testing.T) {
	fx := fixtures(t)
	cfg := cfgFrom(t, "")
	if out := plainAt(t, fx["api-key"], 140, cfg); !strings.Contains(out, "$3.42 · $9.1/h") || !strings.Contains(out, "API") {
		t.Errorf("api-key: %q", out)
	}
	if out := plainAt(t, fx["normal"], 140, cfg); strings.Contains(out, "$") {
		t.Errorf("subscription shows cost: %q", out)
	}
	if out := plainAt(t, fx["normal"], 140, cfgFrom(t, `{"segments":{"cost":{"mode":"always","show_rate":false}}}`)); !strings.Contains(out, "$6.08") || strings.Contains(out, "/h") {
		t.Errorf("cost always: %q", out)
	}
	if out := plainAt(t, fx["api-key"], 140, cfgFrom(t, `{"segments":{"cost":{"mode":"never"}}}`)); strings.Contains(out, "$") {
		t.Errorf("cost never: %q", out)
	}
	if out := plainAt(t, fx["no-rate-limits"], 140, cfg); !strings.Contains(out, "~5h 47%") || !strings.Contains(out, "Opus 63%") {
		t.Errorf("cache fallback: %q", out)
	}
	off := cfgFrom(t, `{"segments":{"five_hour":{"use_usage_cache":false},"weekly":{"use_usage_cache":false,"show_scoped_models":false}}}`)
	if out := plainAt(t, fx["no-rate-limits"], 140, off); strings.Contains(out, "5h") || strings.Contains(out, "Opus 63%") {
		t.Errorf("cache fallback not disabled: %q", out)
	}
}

// allOn enables every segment so each can be checked on its own.
func allOn(t *testing.T) *config.Config {
	c := cfgFrom(t, "")
	for _, b := range c.Segments.Bases() {
		b.Enabled = true
	}
	c.Segments.Cost.Mode = "always"
	c.Segments.Cache.ShowWhen = "always"
	c.Segments.OutputStyle.HideDefault = false
	return c
}

// markers is text each segment prints for the "full" fixture (icons off, wide terminal).
var markers = map[string]string{
	"account": "d***@", "model": "Opus 5.5", "context": "34%", "five_hour": "5h 55%", "weekly": "wk 21%",
	"cost": "$6.08", "cwd": "src/Api", "git": "wt:", "omc": "ralph", "cache": "cache ", "session": "+40",
	"pr": "#123", "vim": "NORMAL", "output_style": "Explanatory", "session_name": "refactor auth flow",
	"clock": ":", "version": "v2.1.346",
}

func TestEverySegmentToggles(t *testing.T) {
	data := fixtures(t)["full"]
	var m map[string]any
	json.Unmarshal(data, &m)
	m["workspace"].(map[string]any)["git_worktree"] = "wt-a"
	// An active OMC mode for this session, so the omc segment has something to show.
	proj := t.TempDir()
	sdir := filepath.Join(proj, "src", "Api", ".omc", "state", "sessions", m["session_id"].(string))
	os.MkdirAll(sdir, 0o755)
	os.WriteFile(filepath.Join(sdir, "ralph-state.json"), []byte(`{"active":true,"iteration":1,"max_iterations":5}`), 0o644)
	m["workspace"].(map[string]any)["current_dir"] = filepath.Join(proj, "src", "Api")
	m["_now"] = float64(time.Now().Unix()) // OMC staleness uses file mtimes
	delete(m, "rate_limits")
	m["rate_limits"] = map[string]any{
		"five_hour": map[string]any{"used_percentage": 55, "resets_at": time.Now().Add(3 * time.Hour).Unix()},
		"seven_day": map[string]any{"used_percentage": 21, "resets_at": time.Now().Add(4 * 24 * time.Hour).Unix()},
	}
	pc := m["prompt_cache"].(map[string]any)
	pc["expires_at"] = time.Now().Add(time.Hour).Unix()
	data, _ = json.Marshal(m)
	markers["cwd"] = "Api"

	for id, mark := range markers {
		on := allOn(t)
		on.Icons = "none"
		out := plainAt(t, data, 1000, on)
		if !strings.Contains(out, mark) {
			t.Errorf("%s enabled: %q missing from %q", id, mark, out)
		}
		on.Segments.Bases()[id].Enabled = false
		off := plainAt(t, data, 1000, on)
		if id == "clock" {
			if strings.Count(off, ":") >= strings.Count(out, ":") {
				t.Errorf("clock disabled but still shown: %q", off)
			}
			continue
		}
		if strings.Contains(off, mark) {
			t.Errorf("%s disabled: %q still in %q", id, mark, off)
		}
	}
}

func TestLayout(t *testing.T) {
	data := fixtures(t)["normal"]
	cfg := cfgFrom(t, `{"icons":"none","layout":{"lines":[["context","model"],["account"]],"separator":" | ","padding":2}}`)
	out := plainAt(t, data, 140, cfg)
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "  ▕") || !strings.Contains(lines[0], "34% | Opus") || !strings.Contains(lines[1], "d***@") {
		t.Errorf("layout: %q", out)
	}
	if out := plainAt(t, data, 50, cfgFrom(t, `{"icons":"none","layout":{"single_line":["model"]}}`)); strings.TrimSpace(out) != "Opus 5.5·med +T" {
		t.Errorf("single_line: %q", out)
	}
	// Hidden by priority: weekly (50) before five_hour (60).
	if out := plainAt(t, data, 30, cfgFrom(t, `{"icons":"none","layout":{"single_line_below_columns":0,"lines":[["model","five_hour","weekly"]]}}`)); !strings.Contains(out, "5h") || strings.Contains(out, "wk") {
		t.Errorf("priority drop: %q", out)
	}
	if out := plainAt(t, data, 30, cfgFrom(t, `{"icons":"none","layout":{"single_line_below_columns":0,"lines":[["model","five_hour","weekly"]]},"segments":{"weekly":{"priority":90}}}`)); strings.Contains(out, "5h") || !strings.Contains(out, "wk") {
		t.Errorf("priority override: %q", out)
	}
}

func TestIcons(t *testing.T) {
	data := fixtures(t)["normal"]
	if out := plainAt(t, data, 140, cfgFrom(t, "")); !strings.Contains(out, "\U000f035b ▕") || !strings.Contains(out, " d***@") {
		t.Errorf("nerd: %q", out)
	}
	if out := plainAt(t, data, 140, cfgFrom(t, `{"icons":"ascii"}`)); !strings.Contains(out, "ctx ▕") || strings.ContainsRune(out, '\U000f035b') {
		t.Errorf("ascii: %q", out)
	}
	if out := plainAt(t, data, 140, cfgFrom(t, `{"icons":"none"}`)); strings.Contains(out, "ctx") || strings.ContainsRune(out, '\U000f035b') {
		t.Errorf("none: %q", out)
	}
	if out := plainAt(t, data, 140, cfgFrom(t, `{"segments":{"context":{"icon":"C:"},"account":{"icon":"none"}}}`)); !strings.Contains(out, "C: ▕") || strings.ContainsRune(out, '') {
		t.Errorf("override: %q", out)
	}
	t.Setenv("CCPULSE_ICONS", "ascii")
	if out := plainAt(t, data, 140, cfgFrom(t, "")); !strings.Contains(out, "ctx ▕") {
		t.Errorf("CCPULSE_ICONS: %q", out)
	}
}

func TestColors(t *testing.T) {
	data := fixtures(t)["near-limit"]
	out := renderAt(t, data, 140, cfgFrom(t, `{"colors":{"palette":{"critical":"#ff0000"}}}`))
	if !strings.Contains(out, "\x1b[38;2;255;0;0m▕") {
		t.Errorf("truecolor critical: %q", out)
	}
	if out := renderAt(t, data, 140, cfgFrom(t, `{"colors":{"enabled":false}}`)); strings.Contains(out, "\x1b[") {
		t.Errorf("colors off: %q", out)
	}
	t.Setenv("NO_COLOR", "") // no-color.org: an empty value does not count
	if out := renderAt(t, data, 140, cfgFrom(t, "")); !strings.Contains(out, "\x1b[") {
		t.Errorf("empty NO_COLOR turned colors off: %q", out)
	}
	t.Setenv("NO_COLOR", "1")
	if out := renderAt(t, data, 140, cfgFrom(t, "")); strings.Contains(out, "\x1b[") {
		t.Errorf("NO_COLOR: %q", out)
	}
}

func TestAccountsMap(t *testing.T) {
	data := fixtures(t)["normal"]
	cfg := cfgFrom(t, `{"accounts":{"00000000-0000-4000-8000-0000000000a1":{"label":"work","color":"purple"}},"segments":{"account":{"show_plan":false}}}`)
	out := renderAt(t, data, 140, cfg)
	if !strings.Contains(out, "48;5;91m") || !strings.Contains(Strip(out), "work ") || strings.Contains(Strip(out), "Team") || strings.Contains(out, "d***@") {
		t.Errorf("accounts map: %q", out)
	}
}

func TestContextMetric(t *testing.T) {
	data := fixtures(t)["normal"] // 68000 of 200000 tokens = 34%; used_percentage 34
	var m map[string]any
	json.Unmarshal(data, &m)
	m["context_window"].(map[string]any)["used_percentage"] = 50
	data, _ = json.Marshal(m)
	if out := plainAt(t, data, 140, cfgFrom(t, "")); !strings.Contains(out, "50%") {
		t.Errorf("auto_compact: %q", out)
	}
	out := plainAt(t, data, 140, cfgFrom(t, `{"segments":{"context":{"metric":"full_window","bar":false}}}`))
	if !strings.Contains(out, "34%") || strings.Contains(out, "▕") {
		t.Errorf("full_window: %q", out)
	}
}

func TestCwdStyles(t *testing.T) {
	data := fixtures(t)["normal"] // /work/acme-api/src/Api
	cases := map[string]string{"basename": "\nApi\n", "full": "/work/acme-api/src/Api", "short": "/…/src/Api"}
	for style, want := range cases {
		out := plainAt(t, data, 140, cfgFrom(t, `{"icons":"none","segments":{"cwd":{"path_style":"`+style+`"}}}`))
		if !strings.Contains(out, want) {
			t.Errorf("%s: want %q in %q", style, want, out)
		}
	}
	if out := renderAt(t, data, 140, cfgFrom(t, `{"segments":{"cwd":{"osc8":false}}}`)); strings.Contains(out, "\x1b]8") {
		t.Errorf("osc8 off: %q", out)
	}
	// hide_paths without hide_links: the link target would carry the full path.
	if out := renderAt(t, data, 140, cfgFrom(t, `{"privacy":{"enabled":true,"hide_links":false}}`)); strings.Contains(out, "acme-api") {
		t.Errorf("private cwd link leaked the path: %q", out)
	}
}

func TestBrokenConfigStillRenders(t *testing.T) {
	data := fixtures(t)["normal"]
	for _, js := range []string{`{`, `[]`, `{"layout":{"lines":"x"},"segments":{"model":{"priority":"high"}},"icons":"emoji"}`,
		`{"layout":{"lines":[["nope","model"]]},"colors":{"palette":{"warn":"chartreuse"}},"segments":{"context":{"thresholds":[90,10]}}}`} {
		c := config.Default()
		if w := config.Parse(c, []byte(js)); len(w) == 0 {
			t.Errorf("%s: want warnings", js)
		}
		if out := plainAt(t, data, 140, c); !strings.Contains(out, "Opus") {
			t.Errorf("%s: %q", js, out)
		}
	}
}

func TestSanitize(t *testing.T) {
	if got := Clean("ma\x1b[31min‮\x07x"); got != "ma[31minx" {
		t.Errorf("clean: %q", got)
	}
	// Labels from config are cleaned too.
	out := renderAt(t, fixtures(t)["normal"], 140, cfgFrom(t, `{"segments":{"five_hour":{"label":"5h\u001b[2J"}}}`))
	if strings.Contains(out, "\x1b[2J") {
		t.Errorf("escape from config label: %q", out)
	}
}

func TestPinnedLimits(t *testing.T) {
	data := fixtures(t)["narrow"] // 5h at 72%, pinned at >= 70
	cfg := cfgFrom(t, `{"layout":{"single_line":["account","model","context","five_hour"]}}`)
	if out := plainAt(t, data, 40, cfg); !strings.Contains(out, "5h 72%") {
		t.Errorf("pinned 5h dropped: %q", out)
	}
}
