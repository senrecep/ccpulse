// Package input decodes the JSON payload Claude Code writes to a statusLine command's stdin.
package input

import "encoding/json"

// Input is the subset of the payload ccpulse uses. Every field may be absent or null.
type Input struct {
	SessionID   string `json:"session_id"`
	SessionName string `json:"session_name"`
	Cwd         string `json:"cwd"`
	Version     string `json:"version"`
	Model       *struct {
		ID          string `json:"id"`
		DisplayName string `json:"display_name"`
	} `json:"model"`
	Workspace *struct {
		CurrentDir  string `json:"current_dir"`
		GitWorktree string `json:"git_worktree"`
	} `json:"workspace"`
	Worktree *struct {
		Name string `json:"name"`
	} `json:"worktree"`
	OutputStyle *struct {
		Name string `json:"name"`
	} `json:"output_style"`
	Vim *struct {
		Mode string `json:"mode"`
	} `json:"vim"`
	PR *struct {
		Number      *float64 `json:"number"`
		URL         string   `json:"url"`
		ReviewState string   `json:"review_state"`
	} `json:"pr"`
	Cost *struct {
		TotalCostUSD      *float64 `json:"total_cost_usd"`
		TotalDurationMS   *float64 `json:"total_duration_ms"`
		TotalLinesAdded   *float64 `json:"total_lines_added"`
		TotalLinesRemoved *float64 `json:"total_lines_removed"`
	} `json:"cost"`
	ContextWindow *struct {
		Size             *float64 `json:"context_window_size"`
		UsedPct          *float64 `json:"used_percentage"`
		TotalInputTokens *float64 `json:"total_input_tokens"`
	} `json:"context_window"`
	Effort *struct {
		Level string `json:"level"`
	} `json:"effort"`
	Thinking *struct {
		Enabled bool `json:"enabled"`
	} `json:"thinking"`
	FastMode   bool `json:"fast_mode"`
	RateLimits *struct {
		FiveHour   *Window `json:"five_hour"`
		SevenDay   *Window `json:"seven_day"`
		SpendLimit *Window `json:"spend_limit"`
	} `json:"rate_limits"`
	PromptCache *struct {
		Warm            bool     `json:"warm"`
		CachingObserved bool     `json:"caching_observed"`
		ExpiresAt       *float64 `json:"expires_at"`
	} `json:"prompt_cache"`

	// Fixture-only overrides (Claude Code never sends these): a fixed clock and inline account data.
	TestNow     *float64        `json:"_now"`
	TestAccount json.RawMessage `json:"_account"`
}

// Window is one rate-limit window.
type Window struct {
	UsedPct  *float64 `json:"used_percentage"`
	ResetsAt *float64 `json:"resets_at"`
}

// Decode fails on type mismatches too: json has already zeroed the bad field, so it would render as 0.
func Decode(data []byte) (*Input, error) {
	in := &Input{}
	return in, json.Unmarshal(data, in)
}

// Dir is the directory the session works in.
func (in *Input) Dir() string {
	if in.Workspace != nil && in.Workspace.CurrentDir != "" {
		return in.Workspace.CurrentDir
	}
	return in.Cwd
}
