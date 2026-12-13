// Package render turns the stdin payload and config into status line text: one function per
// segment, a registry from segment id to function, and a width fitter that shrinks, hides and
// finally truncates segments by priority.
package render

import (
	"hash/fnv"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/senrecep/ccpulse/internal/account"
	"github.com/senrecep/ccpulse/internal/config"
	"github.com/senrecep/ccpulse/internal/gitinfo"
	"github.com/senrecep/ccpulse/internal/input"
	"github.com/senrecep/ccpulse/internal/limits"
	"github.com/senrecep/ccpulse/internal/state"
)

// R is one render: the payload, config and everything derived from them.
type R struct {
	in      *input.Input
	cfg     *config.Config
	seg     *config.Segments
	bases   map[string]*config.Base
	now     time.Time
	acct    *account.File
	auth    string
	icons   string
	private bool
	noColor bool
	roles   map[string]string
	h5, wk  *limits.Win

	repoRoot  *string
	git       *gitinfo.Info
	gitLoaded bool
	omcText   *string
	memo      map[string]string
	emailRE   *regexp.Regexp
}

// segment renders at a detail level: 0 is full, higher levels are narrower.
type segment struct {
	levels int
	render func(r *R, lvl int) string
	nerd   string
	ascii  string
}

// registry is filled in init because segment funcs refer back to it (icons).
var registry map[string]segment

func init() {
	registry = map[string]segment{
		"account":      {2, (*R).account, "", ""},
		"model":        {1, (*R).model, "", ""},
		"context":      {1, (*R).context, "\U000f035b", "ctx"},
		"five_hour":    {2, (*R).fiveHour, "", ""},
		"weekly":       {2, (*R).weekly, "", ""},
		"cost":         {0, (*R).cost, "", ""},
		"cwd":          {1, (*R).cwd, "", ""},
		"git":          {1, (*R).gitSeg, "", "br:"},
		"omc":          {0, (*R).omc, "", ""},
		"cache":        {0, (*R).cache, "", ""},
		"session":      {1, (*R).session, "", ""},
		"pr":           {1, (*R).pr, "", "PR"},
		"vim":          {0, (*R).vim, "", "vim"},
		"output_style": {0, (*R).outputStyle, "", "style"},
		"session_name": {0, (*R).sessionName, "", ""},
		"clock":        {0, (*R).clock, "", ""},
		"version":      {0, (*R).version, "", ""},
	}
}

// New prepares a render. cfg must have been validated (config.Load does that).
func New(in *input.Input, cfg *config.Config) *R {
	r := &R{in: in, cfg: cfg, seg: &cfg.Segments, bases: cfg.Segments.Bases(), now: time.Now(), memo: map[string]string{}}
	if in.TestNow != nil {
		r.now = time.Unix(int64(*in.TestNow), 0)
	}
	r.icons = cfg.Icons
	if v := os.Getenv("CCPULSE_ICONS"); v == "nerd" || v == "ascii" || v == "none" {
		r.icons = v
	}
	r.private = cfg.Privacy.Enabled || state.Truthy(os.Getenv("CCPULSE_PRIVATE"))
	r.noColor = os.Getenv("NO_COLOR") != "" || !cfg.Colors.Enabled // no-color.org: only a non-empty value counts
	r.roles = map[string]string{}
	for _, role := range config.PaletteRoles {
		r.roles[role], _ = config.SGR(cfg.Colors.Palette[role], false)
	}
	r.acct = account.Load(in.TestAccount)
	r.auth = account.AuthKind(in, r.acct.OAuth)
	r.h5, r.wk = limits.Windows(in, r.acct, r.auth, r.now, r.seg.FiveHour, r.seg.Weekly.Limit)
	return r
}

// c wraps s in SGR parameters.
func (r *R) c(sgr, s string) string {
	if sgr == "" || r.noColor || s == "" {
		return s
	}
	return "\x1b[" + sgr + "m" + s + "\x1b[0m"
}

func (r *R) role(name string) string { return r.roles[name] }

// styled uses the segment's style when set, else the theme role.
func (r *R) styled(id, role string) string {
	if b := r.bases[id]; b != nil && b.Style != "" {
		s, _ := config.SGR(b.Style, false)
		return s
	}
	return r.roles[role]
}

func (r *R) icon(id string) string {
	if b := r.bases[id]; b != nil && b.Icon != "" {
		if b.Icon == "none" {
			return ""
		}
		return b.Icon
	}
	switch r.icons {
	case "nerd":
		return registry[id].nerd
	case "ascii":
		return registry[id].ascii
	}
	return ""
}

func (r *R) withIcon(id, text string) string {
	if ic := r.icon(id); ic != "" && text != "" {
		return ic + " " + text
	}
	return text
}

func (r *R) linksOK() bool { return !(r.private && r.cfg.Privacy.HideLinks) }

func osc8(url, text string) string { return "\x1b]8;;" + url + "\x1b\\" + text + "\x1b]8;;\x1b\\" }

func (r *R) render(id string, lvl int) string {
	k := id + strconv.Itoa(lvl)
	if s, ok := r.memo[k]; ok {
		return s
	}
	s := r.guard(registry[id].render(r, lvl)) // per segment, so line truncation cannot cut an email apart
	r.memo[k] = s
	return s
}

func (r *R) pinned(id string) bool {
	if r.bases[id].Priority >= 100 {
		return true
	}
	pin := func(w *limits.Win, at float64) bool { return w != nil && at > 0 && w.Pct >= at }
	return id == "five_hour" && pin(r.h5, r.seg.FiveHour.PinAbovePct) || id == "weekly" && pin(r.wk, r.seg.Weekly.PinAbovePct)
}

type slot struct {
	id          string
	lvl, levels int
	hidden      bool
}

// line renders ids within budget columns: first every segment drops its first detail level (lowest
// priority first), then segments are hidden (lowest first, pinned ones kept), then the remaining
// detail levels go, and as a last resort the line is cut with "…".
func (r *R) line(ids []string, budget int) string {
	var slots []*slot
	for _, id := range ids {
		if b := r.bases[id]; b != nil && b.Enabled {
			slots = append(slots, &slot{id: id, levels: registry[id].levels})
		}
	}
	sep := r.c(r.role("separator"), r.cfg.Layout.Separator)
	draw := func() string {
		var parts []string
		for _, s := range slots {
			if t := r.render(s.id, s.lvl); !s.hidden && t != "" {
				parts = append(parts, t)
			}
		}
		return strings.Join(parts, sep)
	}
	out := draw()
	if Width(out) <= budget {
		return out
	}
	order := slices.Clone(slots)
	slices.SortStableFunc(order, func(a, b *slot) int { return r.bases[a.id].Priority - r.bases[b.id].Priority })
	try := func(change func(s *slot) bool) bool {
		for _, s := range order {
			if change(s) {
				if out = draw(); Width(out) <= budget {
					return true
				}
			}
		}
		return false
	}
	shrink := func(level int) func(s *slot) bool {
		return func(s *slot) bool {
			if s.hidden || s.levels < level {
				return false
			}
			s.lvl = level
			return true
		}
	}
	if try(shrink(1)) || try(func(s *slot) bool { s.hidden = !r.pinned(s.id); return s.hidden }) || try(shrink(2)) {
		return out
	}
	return Truncate(out, budget)
}

// Columns is the terminal width Claude Code passes in COLUMNS (120 when unset).
func Columns() int {
	if n, err := strconv.Atoi(os.Getenv("COLUMNS")); err == nil && n > 0 {
		return n
	}
	return 120
}

// Render returns the status line text, one "\n"-terminated line per non-empty layout line.
func Render(in *input.Input, cfg *config.Config) string {
	r := New(in, cfg)
	cols := Columns()
	lines := cfg.Layout.Lines
	if cols < cfg.Layout.SingleLineBelowColumns {
		lines = [][]string{cfg.Layout.SingleLine}
	}
	pad := strings.Repeat(" ", cfg.Layout.Padding)
	budget := cols - 4 - cfg.Layout.Padding
	var b strings.Builder
	for _, ids := range lines {
		if l := r.line(ids, budget); Width(l) > 0 {
			b.WriteString(pad + l + "\n")
		}
	}
	return r.guard(b.String())
}

// guard is the last line of defense: the signed-in email never leaves the process unmasked.
func (r *R) guard(s string) string {
	o := r.acct.OAuth
	if o == nil || o.Email == "" {
		return s
	}
	if r.emailRE == nil {
		r.emailRE = regexp.MustCompile("(?i)" + regexp.QuoteMeta(o.Email))
	}
	return r.emailRE.ReplaceAllLiteralString(s, account.MaskEmail(o.Email))
}

// Safe renders and falls back to Minimal on any panic.
func Safe(in *input.Input, cfg *config.Config) (out string) {
	defer func() {
		if recover() != nil {
			out = Minimal(in, cfg)
		}
	}()
	return Render(in, cfg)
}

// Minimal is the fallback after a decode error or panic: account label and model name, no color.
func Minimal(in *input.Input, cfg *config.Config) (out string) {
	defer func() {
		if recover() != nil {
			out = "claude\n"
		}
	}()
	r := &R{in: in, cfg: cfg, seg: &cfg.Segments, bases: cfg.Segments.Bases(), now: time.Now(), noColor: true, icons: "none", memo: map[string]string{}}
	r.private = cfg.Privacy.Enabled || state.Truthy(os.Getenv("CCPULSE_PRIVATE"))
	r.acct = account.Load(in.TestAccount)
	label, _ := account.Label(r.acct, r.labelOptions())
	return r.guard(strings.TrimSpace(Clean(label)+" "+r.model(0)) + "\n")
}

func badgeBG(color, key string) string {
	if color != "" {
		if s, err := config.BadgeSGR(color); err == nil {
			return s
		}
	}
	h := fnv.New32a()
	h.Write([]byte(key))
	return "48;5;" + strconv.Itoa(config.BadgePalette[h.Sum32()%uint32(len(config.BadgePalette))])
}
