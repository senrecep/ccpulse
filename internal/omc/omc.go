// Package omc reads oh-my-claudecode session state (optional integration): active modes such as
// "ralph 3/7" and the number of running subagents. Nothing shows unless OMC state exists.
package omc

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/senrecep/ccpulse/internal/config"
	"github.com/senrecep/ccpulse/internal/state"
)

// Roots mirrors OMC's state resolution: OMC_STATE_DIR > .omc-workspace marker > git root > cwd,
// plus ~/.omc and any configured extra dirs.
func Roots(cwd, gitRoot string, extra []string) []string {
	var roots []string
	if d := os.Getenv("OMC_STATE_DIR"); d != "" {
		m, _ := filepath.Glob(filepath.Join(d, "*"))
		roots = append(roots, m...)
	}
	home := state.Home()
	for d := cwd; d != "" && d != home && strings.HasPrefix(d, home+string(filepath.Separator)); d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, ".omc-workspace")); err == nil {
			roots = append(roots, filepath.Join(d, ".omc"))
			break
		}
	}
	if gitRoot != "" {
		roots = append(roots, filepath.Join(gitRoot, ".omc"))
	}
	if cwd != "" {
		roots = append(roots, filepath.Join(cwd, ".omc"))
	}
	roots = append(roots, filepath.Join(home, ".omc"))
	for _, e := range extra {
		if strings.HasPrefix(e, "~/") {
			e = filepath.Join(home, e[2:])
		}
		roots = append(roots, e)
	}
	seen := map[string]bool{}
	out := roots[:0]
	for _, r := range roots {
		if !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	return out
}

type modeState struct {
	Active        bool   `json:"active"`
	Iteration     *int   `json:"iteration"`
	MaxIterations *int   `json:"max_iterations"`
	Phase         string `json:"phase"`
	CurrentPhase  string `json:"current_phase"`
}

// Text shows active modes and running agents for this session, e.g. "ralph 3/7 ag4". Callers sanitize it.
func Text(sessionID, cwd, gitRoot string, now time.Time, opt config.OMC) string {
	sid := state.SafeID(sessionID)
	if sid == "" {
		return ""
	}
	stale := time.Duration(opt.StaleMinutes * float64(time.Minute))
	var parts []string
	agents := 0
	for _, root := range Roots(cwd, gitRoot, opt.StateDirs) {
		sdir := filepath.Join(root, "state", "sessions", sid)
		if _, err := os.Stat(sdir); err != nil {
			continue
		}
		for _, m := range opt.Modes {
			m = state.SafeID(m)
			p := filepath.Join(sdir, m+"-state.json")
			fi, err := os.Stat(p)
			// State files outlive their mode; only a recently written active one counts.
			if m == "" || err != nil || now.Sub(fi.ModTime()) > stale {
				continue
			}
			var s modeState
			if b, err := os.ReadFile(p); err != nil || json.Unmarshal(b, &s) != nil || !s.Active {
				continue
			}
			t := m
			switch {
			case s.Iteration != nil && s.MaxIterations != nil:
				t += fmt.Sprintf(" %d/%d", *s.Iteration, *s.MaxIterations)
			case s.Phase != "":
				t += " " + s.Phase
			case s.CurrentPhase != "":
				t += " " + s.CurrentPhase
			}
			parts = append(parts, t)
		}
		agents += runningAgents(filepath.Join(sdir, "subagent-tracking-state.json"), now, time.Duration(opt.AgentStaleMinutes*float64(time.Minute)))
	}
	if agents > 0 {
		parts = append(parts, fmt.Sprintf("ag%d", agents))
	}
	return strings.Join(parts, " ")
}

func runningAgents(path string, now time.Time, stale time.Duration) int {
	fi, err := os.Stat(path)
	if err != nil || now.Sub(fi.ModTime()) > stale {
		return 0
	}
	var s struct {
		Agents []struct {
			Status string `json:"status"`
		} `json:"agents"`
	}
	b, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(b, &s) != nil {
		return 0
	}
	n := 0
	for _, a := range s.Agents {
		if a.Status == "running" {
			n++
		}
	}
	return n
}
