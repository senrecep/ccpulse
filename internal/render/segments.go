package render

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/senrecep/ccpulse/internal/account"
	"github.com/senrecep/ccpulse/internal/config"
	"github.com/senrecep/ccpulse/internal/gitinfo"
	"github.com/senrecep/ccpulse/internal/limits"
	"github.com/senrecep/ccpulse/internal/omc"
	"github.com/senrecep/ccpulse/internal/state"
)

func (r *R) labelOptions() account.LabelOptions {
	return account.LabelOptions{
		Fallback:  r.seg.Account.LabelFallback,
		Map:       r.cfg.Accounts,
		Private:   r.private,
		HideEmail: r.cfg.Privacy.HideEmailDomain,
		HideOrg:   r.cfg.Privacy.HideOrg,
	}
}

// account: badge with label, then plan (subscriptions) or provider. Level 1 drops the plan, level 2
// also shortens a masked email to its local part ("j***@…").
func (r *R) account(lvl int) string {
	label, color := account.Label(r.acct, r.labelOptions())
	label = Clean(label)
	if i := strings.IndexByte(label, '@'); lvl >= 2 && i > 0 {
		label = label[:i+1] + "…"
	}
	t := r.withIcon("account", label)
	if lvl < 1 {
		p := ""
		switch {
		case r.auth == "sub" && r.seg.Account.ShowPlan:
			p = account.Plan(r.acct.OAuth)
		case r.auth != "sub" && r.seg.Account.ShowAuth:
			p = r.auth
		}
		if p = Clean(p); p != "" {
			t += " " + p
		}
	}
	if r.noColor {
		return t
	}
	sgr := badgeBG(color, r.acct.Key()+os.Getenv("CLAUDE_CONFIG_DIR"))
	if fg, _ := config.SGR(r.seg.Account.Style, false); fg != "" {
		sgr = fg + ";" + sgr
	}
	return "\x1b[" + sgr + "m " + t + " \x1b[0m"
}

var effortFull = map[string]string{"low": "low", "medium": "med", "high": "high", "xhigh": "xhigh", "max": "max"}
var effortShort = map[string]string{"low": "l", "medium": "m", "high": "h", "xhigh": "xh", "max": "mx"}

// model: "Opus 5.5·med +T » 1M". Level 1: "O5.5·m".
func (r *R) model(lvl int) string {
	in, opt := r.in, r.seg.Model
	if in.Model == nil {
		return ""
	}
	name := in.Model.DisplayName
	if name == "" {
		name = in.Model.ID
	}
	name = strings.TrimPrefix(Clean(name), "Claude ")
	if i := strings.Index(name, " ("); i > 0 {
		name = name[:i]
	}
	if s, ok := opt.ShortNames[name]; ok {
		name = Clean(s)
	} else if f := strings.Fields(name); lvl >= 1 && len(f) > 0 {
		name = string([]rune(f[0])[0])
		if len(f) > 1 {
			name += f[1]
		}
	}
	if opt.ShowEffort && in.Effort != nil && in.Effort.Level != "" {
		m := effortFull
		if lvl >= 1 {
			m = effortShort
		}
		e, ok := m[in.Effort.Level]
		if !ok {
			e = Clean(in.Effort.Level)
		}
		name += "·" + e
	}
	if lvl < 1 {
		if opt.ShowThinking && in.Thinking != nil && in.Thinking.Enabled {
			name += " +T"
		}
		if opt.ShowFast && in.FastMode {
			name += " »"
		}
		if cw := in.ContextWindow; opt.Show1M && cw != nil && cw.Size != nil && *cw.Size >= 1_000_000 {
			name += " 1M"
		}
	}
	return r.c(r.styled("model", ""), r.withIcon("model", name))
}

var sevRole = []string{"", "warn", "high", "critical"}

// severity maps p onto 1-3 ascending thresholds, aligned so the last one is always critical.
func severity(p float64, th []float64) int {
	n := 0
	for _, t := range th {
		if p >= t {
			n++
		}
	}
	if n == 0 {
		return 0
	}
	return n + 3 - len(th)
}

// context: "▕███▌░░░░░░▏ 34%". Level 1 drops the bar.
func (r *R) context(lvl int) string {
	opt := r.seg.Context
	cw := r.in.ContextWindow
	var pct *float64
	if cw != nil {
		pct = cw.UsedPct
		if opt.Metric == "full_window" {
			pct = nil
			if cw.TotalInputTokens != nil && cw.Size != nil && *cw.Size > 0 {
				p := *cw.TotalInputTokens * 100 / *cw.Size
				pct = &p
			}
		}
	}
	if pct == nil {
		return r.withIcon("context", r.c(r.role("muted"), "—"))
	}
	p := max(0, min(100, *pct))
	role := sevRole[severity(p, opt.Thresholds)]
	if role == "" {
		role = "good"
	}
	t := fmt.Sprintf("%.0f%%", p)
	if opt.Bar && lvl < 1 {
		w := opt.BarWidth
		cells := p * float64(w) / 100
		full := int(cells)
		half := 0
		if cells-float64(full) >= 0.5 && full < w {
			half = 1
		}
		t = "▕" + strings.Repeat("█", full) + strings.Repeat("▌", half) + strings.Repeat("░", w-full-half) + "▏ " + t
	}
	return r.withIcon("context", r.c(r.styledValue("context", role), t))
}

// styledValue lets a segment style override only the neutral (below-threshold) color.
func (r *R) styledValue(id, role string) string {
	if role == "good" || role == "" {
		return r.styled(id, role)
	}
	return r.role(role)
}

// limit renders "5h 41% ▲ →100% 1h05m · 2h13m".
func (r *R) limit(id string, w *limits.Win, opt config.Limit, showETA, showReset bool) string {
	if w == nil {
		return ""
	}
	var b strings.Builder
	if w.Cached {
		b.WriteString("~")
	}
	if opt.Label != "" {
		b.WriteString(Clean(opt.Label) + " ")
	}
	fmt.Fprintf(&b, "%.0f%%", w.Pct)
	p, ok := limits.Pace(*w, r.now, opt)
	ahead := ok && p > opt.PaceThreshold
	etaShown := false
	if opt.ShowPace && ahead {
		b.WriteString(" ▲")
	} else if opt.ShowPace && ok && p < 2-opt.PaceThreshold {
		b.WriteString(" ▼")
	}
	if showETA && opt.ShowETA && ahead {
		b.WriteString(" →100% " + limits.FmtDur(limits.ETA(*w, r.now)))
		etaShown = true
	}
	if showReset && opt.ShowReset && !w.Reset.IsZero() {
		if etaShown {
			b.WriteString(" ·")
		}
		b.WriteString(" " + limits.FmtDur(w.Reset.Sub(r.now)))
	}
	sev := severity(w.Pct, opt.Thresholds)
	if ok && p > 1.3 { // 30% ahead of the clock
		sev = max(sev, 2)
	} else if ok && p > 1.0 {
		sev = max(sev, 1)
	}
	role := sevRole[sev]
	if role == "" && w.Cached {
		role = "muted"
	}
	return r.withIcon(id, r.c(r.styledValue(id, role), b.String()))
}

// fiveHour levels: 1 no ETA, 2 no reset time.
func (r *R) fiveHour(lvl int) string {
	return r.limit("five_hour", r.h5, r.seg.FiveHour, lvl < 1, lvl < 2)
}

// weekly levels: 1 no reset time, 2 no ETA. Per-model limits follow as " · Opus 63%".
func (r *R) weekly(lvl int) string {
	opt := r.seg.Weekly
	t := r.limit("weekly", r.wk, opt.Limit, lvl < 2, lvl < 1)
	if t == "" || !opt.ShowScopedModels {
		return t
	}
	for _, s := range limits.ScopedModels(r.acct, r.now, opt) {
		role := "warn"
		if s.Pct >= 90 {
			role = "critical"
		} else if s.Pct >= 70 {
			role = "high"
		}
		t += r.c(r.role("muted"), " ·") + r.c(r.role(role), fmt.Sprintf(" %s %.0f%%", Clean(s.Model), s.Pct))
	}
	return t
}

// cost: "$3.42 · $9.1/h".
func (r *R) cost(int) string {
	opt := r.seg.Cost
	c := r.in.Cost
	if opt.Mode == "never" || (opt.Mode == "auto" && r.auth == "sub") || c == nil || c.TotalCostUSD == nil {
		return ""
	}
	usd := *c.TotalCostUSD
	t := fmt.Sprintf("$%.2f", usd)
	if d := c.TotalDurationMS; opt.ShowRate && d != nil && *d >= 60_000 {
		t += fmt.Sprintf(" · $%.1f/h", usd/(*d/3.6e6))
	}
	return r.c(r.styled("cost", ""), r.withIcon("cost", t))
}

func (r *R) repo() string {
	if r.repoRoot == nil {
		root := ""
		if d := r.in.Dir(); d != "" {
			root, _ = gitinfo.FindRepo(d)
		}
		r.repoRoot = &root
	}
	return *r.repoRoot
}

// cwd: path in the configured style, a file:// link when allowed. Level 1: basename.
func (r *R) cwd(lvl int) string {
	opt := r.seg.Cwd
	cwd := r.in.Dir()
	if cwd == "" {
		return ""
	}
	style := opt.PathStyle
	if lvl >= 1 || (r.private && r.cfg.Privacy.HidePaths) {
		style = "basename"
	}
	home := state.Home()
	tilde := func(p string) (prefix, rest string) {
		if home != "" && (p == home || strings.HasPrefix(p, home+"/")) {
			return "~", p[len(home):]
		}
		return "", p
	}
	short := func() string {
		prefix, rest := tilde(cwd)
		parts := strings.Split(strings.Trim(rest, "/"), "/")
		if len(parts) > opt.MaxSegments {
			rest = "/…/" + strings.Join(parts[len(parts)-opt.MaxSegments:], "/")
		}
		return prefix + rest
	}
	var disp string
	switch style {
	case "basename":
		disp = filepath.Base(cwd)
	case "full":
		p, rest := tilde(cwd)
		disp = p + rest
	case "repo_relative":
		if root := r.repo(); root != "" {
			disp = filepath.Base(root)
			if rel, err := filepath.Rel(root, cwd); err == nil && rel != "." {
				disp += "/" + rel
			}
			break
		}
		disp = short()
	default:
		disp = short()
	}
	disp = r.c(r.styled("cwd", ""), r.withIcon("cwd", Clean(disp)))
	if !opt.OSC8 || !r.linksOK() || (r.private && r.cfg.Privacy.HidePaths) { // the link target is the full path
		return disp
	}
	return osc8((&url.URL{Scheme: "file", Path: cwd}).String(), disp)
}

func (r *R) gitInfo() *gitinfo.Info {
	if !r.gitLoaded {
		r.gitLoaded = true
		if d := r.in.Dir(); d != "" {
			g := r.seg.Git
			r.git = gitinfo.Load(d, r.now, gitinfo.Options{TTL: time.Duration(g.CacheTTLSeconds) * time.Second, LockStale: time.Duration(g.LockStaleSeconds) * time.Second, RefreshTimeout: time.Duration(g.RefreshTimeoutSec) * time.Second})
		}
	}
	return r.git
}

// gitSeg: "branch ●3 +1 ↑2↓1 wt:name". Level 1 drops counts and ahead/behind.
func (r *R) gitSeg(lvl int) string {
	opt := r.seg.Git
	wt := ""
	if w := r.in.Workspace; w != nil && w.GitWorktree != "" {
		wt = w.GitWorktree
	} else if r.in.Worktree != nil {
		wt = r.in.Worktree.Name
	}
	var t string
	if g := r.gitInfo(); g != nil && g.Branch != "" {
		t = r.withIcon("git", r.c(r.styled("git", ""), Clean(g.Branch)))
		if lvl < 1 && opt.ShowCounts {
			if g.Mod > 0 {
				t += r.c(r.role("warn"), fmt.Sprintf(" ●%d", g.Mod))
			}
			if g.Untr > 0 {
				t += r.c(r.role("muted"), fmt.Sprintf(" +%d", g.Untr))
			}
		}
		if lvl < 1 && opt.ShowAheadBehind {
			ab := ""
			if g.Ahead > 0 {
				ab += fmt.Sprintf("↑%d", g.Ahead)
			}
			if g.Behind > 0 {
				ab += fmt.Sprintf("↓%d", g.Behind)
			}
			if ab != "" {
				t += " " + r.c(r.role("accent"), ab)
			}
		}
	}
	if wt != "" && opt.ShowWorktree {
		t = strings.TrimSpace(t + " wt:" + Clean(wt))
	}
	return t
}

func (r *R) omc(int) string {
	if r.omcText == nil {
		s := ""
		if d := r.in.Dir(); d != "" {
			s = omc.Text(r.in.SessionID, d, r.repo(), r.now, r.seg.OMC)
		}
		r.omcText = &s
	}
	return r.withIcon("omc", r.c(r.styled("omc", "accent"), Clean(*r.omcText)))
}

// cache: "cold" or "cache 42s" when about to expire (or always, if configured).
func (r *R) cache(int) string {
	opt := r.seg.Cache
	pc := r.in.PromptCache
	if pc == nil || opt.ShowWhen == "never" {
		return ""
	}
	var t, role string
	switch left := limits.Epoch(pc.ExpiresAt).Sub(r.now); {
	case !pc.Warm && pc.CachingObserved:
		t, role = "cold", "accent"
	case pc.Warm && pc.ExpiresAt != nil && left > 0 && left.Seconds() < opt.ExpiringSeconds:
		t, role = fmt.Sprintf("cache %ds", int(left.Seconds())), "warn"
	case opt.ShowWhen == "always" && pc.Warm && pc.ExpiresAt != nil && left > 0:
		t, role = "cache "+limits.FmtDur(left), "muted"
	case opt.ShowWhen == "always" && pc.Warm:
		t, role = "cache warm", "muted"
	}
	return r.withIcon("cache", r.c(r.styled("cache", role), t))
}

// session: "45m +40 -3". Level 1 drops the line counts.
func (r *R) session(lvl int) string {
	opt := r.seg.Session
	c := r.in.Cost
	if c == nil {
		return ""
	}
	var parts []string
	if opt.ShowDuration && c.TotalDurationMS != nil {
		parts = append(parts, limits.FmtDur(time.Duration(*c.TotalDurationMS)*time.Millisecond))
	}
	if opt.ShowLines && lvl < 1 && c.TotalLinesAdded != nil && c.TotalLinesRemoved != nil {
		parts = append(parts, r.c(r.role("good"), fmt.Sprintf("+%.0f", *c.TotalLinesAdded))+" "+r.c(r.role("critical"), fmt.Sprintf("-%.0f", *c.TotalLinesRemoved)))
	}
	return r.withIcon("session", r.c(r.styled("session", ""), strings.Join(parts, " ")))
}

// pr: "#123 approved", linked to the PR when allowed. Level 1 drops the state.
func (r *R) pr(lvl int) string {
	opt := r.seg.PR
	p := r.in.PR
	if p == nil || p.Number == nil {
		return ""
	}
	t := fmt.Sprintf("#%.0f", *p.Number)
	if u := Clean(p.URL); opt.OSC8 && r.linksOK() && (strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://")) && !strings.Contains(u, "\x1b") {
		t = osc8(u, t)
	}
	if s := Clean(p.ReviewState); opt.ShowState && lvl < 1 && s != "" {
		t += " " + strings.ReplaceAll(s, "_", " ")
	}
	return r.withIcon("pr", r.c(r.styled("pr", ""), t))
}

func (r *R) vim(int) string {
	if r.in.Vim == nil {
		return ""
	}
	return r.withIcon("vim", r.c(r.styled("vim", "accent"), Clean(r.in.Vim.Mode)))
}

func (r *R) outputStyle(int) string {
	o := r.in.OutputStyle
	if o == nil || (r.seg.OutputStyle.HideDefault && o.Name == "default") {
		return ""
	}
	return r.withIcon("output_style", r.c(r.styled("output_style", ""), Clean(o.Name)))
}

func (r *R) sessionName(int) string {
	n := []rune(r.guard(Clean(r.in.SessionName))) // mask before cutting, or a cut email escapes guard
	if m := r.seg.SessionName.MaxLength; len(n) > m {
		n = append(n[:m-1], '…')
	}
	return r.withIcon("session_name", r.c(r.styled("session_name", ""), string(n)))
}

func (r *R) clock(int) string {
	return r.withIcon("clock", r.c(r.styled("clock", ""), Clean(r.now.Format(r.seg.Clock.Format))))
}

func (r *R) version(int) string {
	v := Clean(r.in.Version)
	if v == "" {
		return ""
	}
	return r.withIcon("version", r.c(r.styled("version", "muted"), "v"+v))
}
