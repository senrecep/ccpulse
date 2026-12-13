// Package account reads the signed-in account from Claude Code's ~/.claude.json and derives the
// label, plan and auth kind shown in the status line. oauthAccount and cachedUsageUtilization are
// undocumented Claude Code internals; every field is optional.
package account

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/senrecep/ccpulse/internal/config"
	"github.com/senrecep/ccpulse/internal/input"
	"github.com/senrecep/ccpulse/internal/state"
)

// File is the subset of ~/.claude.json we decode.
type File struct {
	OAuth *OAuth      `json:"oauthAccount"`
	Usage *UsageCache `json:"cachedUsageUtilization"`
}

type OAuth struct {
	AccountUUID       string `json:"accountUuid"`
	OrgUUID           string `json:"organizationUuid"`
	Email             string `json:"emailAddress"`
	OrgType           string `json:"organizationType"`
	BillingType       string `json:"billingType"`
	SeatTier          string `json:"seatTier"`
	UserRateLimitTier string `json:"userRateLimitTier"`
}

type UsageCache struct {
	AccountUUID string       `json:"accountUuid"`
	FetchedAtMs float64      `json:"fetchedAtMs"`
	Utilization *Utilization `json:"utilization"`
}

type Utilization struct {
	FiveHour *CacheWin `json:"five_hour"`
	SevenDay *CacheWin `json:"seven_day"`
	Limits   []struct {
		Kind     string   `json:"kind"`
		Percent  *float64 `json:"percent"`
		ResetsAt string   `json:"resets_at"`
		Scope    *struct {
			Model *struct {
				DisplayName string `json:"display_name"`
			} `json:"model"`
		} `json:"scope"`
	} `json:"limits"`
}

type CacheWin struct {
	Utilization *float64 `json:"utilization"`
	ResetsAt    string   `json:"resets_at"`
}

// ClaudeJSONPath honours CLAUDE_CONFIG_DIR like Claude Code does.
func ClaudeJSONPath() string {
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return filepath.Join(d, ".claude.json")
	}
	return filepath.Join(state.Home(), ".claude.json")
}

// Load reads oauthAccount + cachedUsageUtilization. Claude Code rewrites the file often, so a torn
// read falls back to the last good copy. Fixtures pass the account inline instead.
func Load(inline json.RawMessage) *File {
	var a File
	if len(inline) > 0 {
		json.Unmarshal(inline, &a)
		return &a
	}
	path := ClaudeJSONPath()
	last := ""
	if d := state.Dir(); d != "" {
		last = filepath.Join(d, "acct-last-"+state.Sha8(path)+".json")
	}
	if data, err := os.ReadFile(path); err == nil {
		if json.Unmarshal(data, &a) == nil {
			if last != "" {
				saveLastGood(path, last, a)
			}
			return &a
		}
		a = File{}
	}
	if last == "" {
		return &File{}
	}
	if b, err := os.ReadFile(last); err == nil && json.Unmarshal(b, &a) == nil {
		return &a
	}
	return &File{}
}

func saveLastGood(src, dst string, a File) {
	sfi, err := os.Stat(src)
	if err != nil {
		return
	}
	if dfi, err := os.Stat(dst); err == nil && !dfi.ModTime().Before(sfi.ModTime()) {
		return
	}
	if a.OAuth != nil {
		o := *a.OAuth
		o.Email = MaskEmail(o.Email) // never persist the full address
		a.OAuth = &o
	}
	if b, err := json.Marshal(a); err == nil {
		state.WriteAtomic(dst, b)
	}
}

// MaskEmail keeps the first character and the domain: j***@example.com.
func MaskEmail(e string) string {
	i := strings.IndexByte(e, '@')
	if i < 1 {
		return "acct"
	}
	r := []rune(e[:i])
	return string(r[0]) + "***" + e[i:]
}

// Key identifies the account for label lookup and badge color.
func (a *File) Key() string {
	if o := a.OAuth; o != nil {
		if o.AccountUUID != "" {
			return o.AccountUUID
		}
		return o.OrgUUID
	}
	return ""
}

// Plan maps oauthAccount fields to a short label: Team·5x, Max20x, Pro, Ent. Unknown types show a
// shortened raw value.
func Plan(o *OAuth) string {
	if o == nil {
		return ""
	}
	mult := ""
	switch t := o.UserRateLimitTier; {
	case strings.Contains(t, "20x"):
		mult = "20x"
	case strings.Contains(t, "5x"):
		mult = "5x"
	}
	switch o.OrgType {
	case "":
		return ""
	case "claude_team":
		if mult != "" {
			return "Team·" + mult
		}
		return "Team"
	case "claude_enterprise":
		return "Ent"
	case "claude_max":
		return "Max" + mult
	case "claude_pro":
		return "Pro"
	}
	s := []rune(strings.TrimPrefix(o.OrgType, "claude_"))
	return string(s[:min(len(s), 6)])
}

// AuthKind returns "sub" for subscriptions, else the provider shown instead of a plan.
func AuthKind(in *input.Input, o *OAuth) string {
	if rl := in.RateLimits; rl != nil {
		if rl.SpendLimit != nil {
			return "gateway"
		}
		return "sub"
	}
	for _, p := range [][2]string{{"CLAUDE_CODE_USE_BEDROCK", "bedrock"}, {"CLAUDE_CODE_USE_VERTEX", "vertex"}, {"CLAUDE_CODE_USE_FOUNDRY", "foundry"}} {
		if state.Truthy(os.Getenv(p[0])) {
			return p[1]
		}
	}
	if u := os.Getenv("ANTHROPIC_BASE_URL"); (u != "" && !strings.HasPrefix(u, "https://api.anthropic.com")) || os.Getenv("ANTHROPIC_AUTH_TOKEN") != "" {
		return "gateway"
	}
	if o != nil && strings.Contains(o.BillingType, "subscription") {
		return "sub" // before the first API response rate_limits is absent
	}
	return "API"
}

// UsageFresh guards cachedUsageUtilization: same account and fetched less than maxAge ago.
func UsageFresh(a *File, now time.Time, maxAge time.Duration) bool {
	if a.Usage == nil || a.Usage.Utilization == nil || a.OAuth == nil || a.OAuth.AccountUUID == "" || a.Usage.AccountUUID != a.OAuth.AccountUUID {
		return false
	}
	age := now.Sub(time.UnixMilli(int64(a.Usage.FetchedAtMs)))
	return age < maxAge && age > -time.Minute
}

// LabelOptions carries the config the label needs.
type LabelOptions struct {
	Fallback  []string // "map", "config_dir", "masked_email"
	Map       map[string]config.AccountEntry
	Private   bool
	HideEmail bool // private: masked email becomes "acct"
	HideOrg   bool // private: config_dir label becomes "acct"
}

// Label picks the visible account label and the configured badge color (may be "").
// The result is never a full email address.
func Label(a *File, opt LabelOptions) (label, color string) {
	for _, src := range opt.Fallback {
		switch src {
		case "map":
			if o := a.OAuth; o != nil {
				for _, k := range []string{o.AccountUUID, o.OrgUUID} {
					if e, ok := opt.Map[k]; ok && k != "" && e.Label != "" {
						return safe(e.Label, opt), e.Color
					}
				}
			}
		case "config_dir":
			if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
				if opt.Private && opt.HideOrg {
					return "acct", ""
				}
				return safe(filepath.Base(d), opt), ""
			}
		case "masked_email":
			if a.OAuth != nil && a.OAuth.Email != "" {
				return safe(a.OAuth.Email, opt), ""
			}
		}
	}
	return "acct", ""
}

// safe masks anything that looks like an email, whatever its source.
func safe(s string, opt LabelOptions) string {
	if !strings.Contains(s, "@") {
		return s
	}
	if opt.Private && opt.HideEmail {
		return "acct"
	}
	return MaskEmail(s)
}
