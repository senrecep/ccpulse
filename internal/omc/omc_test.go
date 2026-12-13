package omc

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/senrecep/ccpulse/internal/config"
)

func TestText(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("OMC_STATE_DIR", "")
	opt := config.Default().Segments.OMC
	proj := t.TempDir()
	sid := "sess-1"
	sdir := filepath.Join(proj, ".omc", "state", "sessions", sid)
	os.MkdirAll(sdir, 0o755)
	write := func(name, body string, age time.Duration) {
		p := filepath.Join(sdir, name)
		os.WriteFile(p, []byte(body), 0o644)
		mt := time.Now().Add(-age)
		os.Chtimes(p, mt, mt)
	}
	now := time.Now()
	write("ralph-state.json", `{"active":true,"iteration":3,"max_iterations":7}`, time.Hour) // stale
	write("autopilot-state.json", `{"active":false,"phase":"exec"}`, 0)                      // inactive
	if got := Text(sid, proj, "", now, opt); got != "" {
		t.Errorf("stale/inactive state shown: %q", got)
	}
	write("ralph-state.json", `{"active":true,"iteration":3,"max_iterations":7}`, time.Minute)
	write("subagent-tracking-state.json", `{"agents":[{"status":"running"},{"status":"completed"},{"status":"running"}]}`, time.Minute)
	if got := Text(sid, proj, "", now, opt); got != "ralph 3/7 ag2" {
		t.Errorf("got %q", got)
	}
	if got := Text("../../etc", proj, "", now, opt); got != "" {
		t.Errorf("path traversal sid: %q", got)
	}
	opt.Modes = []string{"autopilot"}
	if got := Text(sid, proj, "", now, opt); got != "ag2" {
		t.Errorf("modes filter: %q", got)
	}
	// Extra state dirs are searched too.
	other := t.TempDir()
	os.MkdirAll(filepath.Join(other, "state", "sessions", "s2"), 0o755)
	os.WriteFile(filepath.Join(other, "state", "sessions", "s2", "ralph-state.json"), []byte(`{"active":true,"iteration":1}`), 0o644)
	opt = config.Default().Segments.OMC
	opt.StateDirs = []string{other}
	if got := Text("s2", t.TempDir(), "", now, opt); got != "ralph" {
		t.Errorf("state_dirs: %q", got)
	}
}
