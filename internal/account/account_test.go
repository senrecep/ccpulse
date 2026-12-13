package account

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/senrecep/ccpulse/internal/config"
	"github.com/senrecep/ccpulse/internal/input"
)

func clearEnv(t *testing.T) {
	for _, k := range []string{"CLAUDE_CONFIG_DIR", "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY", "ANTHROPIC_BASE_URL", "ANTHROPIC_AUTH_TOKEN"} {
		t.Setenv(k, "")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("TMPDIR", t.TempDir())
}

func TestAuthMatrix(t *testing.T) {
	sub := &OAuth{BillingType: "stripe_subscription"}
	cases := []struct {
		name string
		in   string
		env  map[string]string
		o    *OAuth
		want string
	}{
		{"rate_limits", `{"rate_limits":{"five_hour":{"used_percentage":10}}}`, nil, nil, "sub"},
		{"spend_limit", `{"rate_limits":{"spend_limit":{"used_percentage":10}}}`, nil, sub, "gateway"},
		{"rl beats env", `{"rate_limits":{}}`, map[string]string{"CLAUDE_CODE_USE_BEDROCK": "1"}, nil, "sub"},
		{"bedrock", `{}`, map[string]string{"CLAUDE_CODE_USE_BEDROCK": "1"}, sub, "bedrock"},
		{"vertex", `{}`, map[string]string{"CLAUDE_CODE_USE_VERTEX": "true"}, nil, "vertex"},
		{"foundry", `{}`, map[string]string{"CLAUDE_CODE_USE_FOUNDRY": "1"}, nil, "foundry"},
		{"bedrock=0", `{}`, map[string]string{"CLAUDE_CODE_USE_BEDROCK": "0"}, nil, "API"},
		{"base url", `{}`, map[string]string{"ANTHROPIC_BASE_URL": "https://gw.internal.test"}, sub, "gateway"},
		{"default base url", `{}`, map[string]string{"ANTHROPIC_BASE_URL": "https://api.anthropic.com"}, sub, "sub"},
		{"auth token", `{}`, map[string]string{"ANTHROPIC_AUTH_TOKEN": "x"}, nil, "gateway"},
		{"pre-first-response sub", `{}`, nil, sub, "sub"},
		{"api", `{}`, nil, &OAuth{BillingType: "api"}, "API"},
		{"nothing", `{}`, nil, nil, "API"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			clearEnv(t)
			for k, v := range c.env {
				t.Setenv(k, v)
			}
			in, _ := input.Decode([]byte(c.in))
			if got := AuthKind(in, c.o); got != c.want {
				t.Errorf("got %s want %s", got, c.want)
			}
		})
	}
}

func TestPlan(t *testing.T) {
	cases := map[OAuth]string{
		{OrgType: "claude_team", UserRateLimitTier: "default_claude_max_5x"}: "Team·5x",
		{OrgType: "claude_team"}: "Team",
		{OrgType: "claude_max", UserRateLimitTier: "default_claude_max_20x"}: "Max20x",
		{OrgType: "claude_pro"}:         "Pro",
		{OrgType: "claude_enterprise"}:  "Ent",
		{OrgType: "claude_galaxybrain"}: "galaxy",
	}
	for o, want := range cases {
		if got := Plan(&o); got != want {
			t.Errorf("%+v: got %q want %q", o, got, want)
		}
	}
}

func TestUsageFresh(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	mk := func(acct, cache string, age time.Duration) *File {
		return &File{OAuth: &OAuth{AccountUUID: acct}, Usage: &UsageCache{AccountUUID: cache, FetchedAtMs: float64(now.Add(-age).UnixMilli()), Utilization: &Utilization{}}}
	}
	if !UsageFresh(mk("a", "a", time.Minute), now, 15*time.Minute) {
		t.Error("fresh same-account cache rejected")
	}
	if UsageFresh(mk("a", "b", time.Minute), now, 15*time.Minute) {
		t.Error("other account's cache accepted")
	}
	if UsageFresh(mk("a", "a", 16*time.Minute), now, 15*time.Minute) {
		t.Error("stale cache accepted")
	}
}

func TestLabel(t *testing.T) {
	clearEnv(t)
	a := &File{OAuth: &OAuth{AccountUUID: "u1", OrgUUID: "o1", Email: "jane@example.test"}}
	all := []string{"map", "config_dir", "masked_email"}
	m := map[string]config.AccountEntry{"o1": {Label: "work", Color: "blue"}}
	if l, c := Label(a, LabelOptions{Fallback: all, Map: m}); l != "work" || c != "blue" {
		t.Errorf("map by org: %q %q", l, c)
	}
	if l, _ := Label(a, LabelOptions{Fallback: all}); l != "j***@example.test" {
		t.Errorf("masked: %q", l)
	}
	if l, _ := Label(a, LabelOptions{Fallback: all, Private: true, HideEmail: true}); l != "acct" {
		t.Errorf("private: %q", l)
	}
	if l, _ := Label(a, LabelOptions{Fallback: all, Map: map[string]config.AccountEntry{"u1": {Label: "x@y.test"}}}); l != "x***@y.test" {
		t.Errorf("email-shaped map label: %q", l)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(t.TempDir(), "claude-personal"))
	if l, _ := Label(a, LabelOptions{Fallback: all}); l != "claude-personal" {
		t.Errorf("config_dir: %q", l)
	}
	if l, _ := Label(a, LabelOptions{Fallback: all, Private: true, HideOrg: true}); l != "acct" {
		t.Errorf("config_dir private: %q", l)
	}
	if l, _ := Label(a, LabelOptions{}); l != "acct" {
		t.Errorf("no sources: %q", l)
	}
	if got := MaskEmail("someone@corp.example"); got != "s***@corp.example" {
		t.Errorf("mask: %q", got)
	}
}

func TestLoadKeepsMaskedLastGood(t *testing.T) {
	clearEnv(t)
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	p := filepath.Join(dir, ".claude.json")
	os.WriteFile(p, []byte(`{"oauthAccount":{"accountUuid":"u1","emailAddress":"jane@example.test"},"other":1}`), 0o600)
	if a := Load(nil); a.OAuth == nil || a.OAuth.Email != "jane@example.test" {
		t.Fatalf("load: %+v", a.OAuth)
	}
	os.WriteFile(p, []byte(`{"oauthAccount":`), 0o600) // torn write
	a := Load(nil)
	if a.OAuth == nil || a.OAuth.AccountUUID != "u1" || strings.Contains(a.OAuth.Email, "jane@") {
		t.Errorf("last good: %+v", a.OAuth)
	}
}
