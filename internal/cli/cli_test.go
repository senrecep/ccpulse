package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/senrecep/ccpulse/internal/gitinfo"
)

func setup(t *testing.T) string {
	t.Helper()
	gitinfo.Spawn = false
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("TMPDIR", t.TempDir())
	for _, k := range []string{"CLAUDE_CONFIG_DIR", "CCPULSE_CONFIG", "XDG_CONFIG_HOME", "CCPULSE_PRIVATE", "CCPULSE_ICONS", "NO_COLOR", "COLUMNS"} {
		t.Setenv(k, "")
	}
	return home
}

func run(t *testing.T, stdin string, args ...string) (string, string, int) {
	t.Helper()
	var out, errb bytes.Buffer
	code := Run(args, Env{Version: "v0.0.0-test", Fixtures: os.DirFS("../../testdata/fixtures"), Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &errb})
	return out.String(), errb.String(), code
}

func TestRenderAndBrokenConfig(t *testing.T) {
	home := setup(t)
	fx, _ := os.ReadFile("../../testdata/fixtures/normal.json")
	if out, _, code := run(t, string(fx)); code != 0 || !strings.Contains(out, "Opus 5.5") {
		t.Errorf("render: %d %q", code, out)
	}
	bad := filepath.Join(home, "bad.json")
	os.WriteFile(bad, []byte(`{"layout":`), 0o644)
	if out, _, _ := run(t, string(fx), "--config", bad); !strings.Contains(out, "Opus 5.5") {
		t.Errorf("broken config: %q", out)
	}
	if out, _, _ := run(t, "garbage"); strings.TrimSpace(out) == "" {
		t.Error("bad stdin printed nothing")
	}
}

func TestInitConfig(t *testing.T) {
	home := setup(t)
	p := filepath.Join(home, ".config", "ccpulse", "config.json")
	if out, _, _ := run(t, "", "config", "--path"); strings.TrimSpace(out) != p {
		t.Errorf("path: %q", out)
	}
	if _, _, code := run(t, "", "init"); code != 0 {
		t.Fatal("init failed")
	}
	if _, errs, code := run(t, "", "init"); code == 0 || !strings.Contains(errs, "--force") {
		t.Error("init overwrote without --force")
	}
	if _, _, code := run(t, "", "init", "--force"); code != 0 {
		t.Error("init --force failed")
	}
	out, _, _ := run(t, "", "config")
	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil || m["$schema"] == nil || m["segments"] == nil {
		t.Errorf("config output: %v", err)
	}
	if _, _, code := run(t, "", "nope"); code != 2 {
		t.Error("unknown command accepted")
	}
	if out, _, _ := run(t, "", "version"); !strings.Contains(out, "v0.0.0-test") {
		t.Errorf("version: %q", out)
	}
}

func TestDoctor(t *testing.T) {
	home := setup(t)
	os.WriteFile(filepath.Join(home, ".claude.json"), []byte(`{"oauthAccount":{"accountUuid":"00000000-0000-4000-8000-000000000009","emailAddress":"someone@private.test","organizationType":"claude_pro","billingType":"stripe_subscription"}}`), 0o600)
	cfg := filepath.Join(home, "c.json")
	os.WriteFile(cfg, []byte(`{"colours":true,"icons":"emoji"}`), 0o644)
	out, _, code := run(t, "", "doctor", "--config", cfg)
	if code != 0 {
		t.Fatal(code)
	}
	for _, want := range []string{"colours: unknown key", "icons:", "s***@private.test", "plan Pro", "no statusLine set", "render:"} {
		if !strings.Contains(out, want) {
			t.Errorf("doctor missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "someone@private.test") {
		t.Error("doctor printed the full email")
	}
}

func TestPreview(t *testing.T) {
	setup(t)
	out, _, code := run(t, "", "preview", "--columns", "90")
	if code != 0 || strings.Count(out, "── ") != 8 || !strings.Contains(out, "(COLUMNS=90)") {
		t.Errorf("preview: %d\n%s", code, out)
	}
	if _, _, code := run(t, "", "preview", "does-not-exist"); code != 1 {
		t.Error("missing fixture not reported")
	}
}

func TestInstallUninstall(t *testing.T) {
	home := setup(t)
	exePath = func() (string, error) { return "/opt/bin/ccpulse", nil }
	sp := filepath.Join(home, "settings.json")
	orig := `{"model":"opus","statusLine":{"type":"command","command":"~/bin/old-line"},"hooks":{"x":[1,2.50,10000000000000001]},"url":"a<b>&c"}`
	os.WriteFile(sp, []byte(orig), 0o644)

	if out, _, _ := run(t, "", "install", "--dry-run", "--settings", sp); !strings.Contains(out, "/opt/bin/ccpulse") {
		t.Errorf("dry run: %q", out)
	}
	if b, _ := os.ReadFile(sp); string(b) != orig {
		t.Fatal("dry run wrote the file")
	}
	if _, errs, code := run(t, "", "install", "--settings", sp); code != 0 {
		t.Fatal(errs)
	}
	b, _ := os.ReadFile(sp)
	for _, want := range []string{`"command": "/opt/bin/ccpulse"`, `"refreshInterval": 30`, `"padding": 0`, `"model": "opus"`, `10000000000000001`, `2.50`, `"a<b>&c"`} {
		if !bytes.Contains(b, []byte(want)) {
			t.Errorf("settings missing %s:\n%s", want, b)
		}
	}
	if fi, _ := os.Stat(sp); fi.Mode().Perm() != 0o644 {
		t.Errorf("mode changed: %v", fi.Mode())
	}
	backups, _ := filepath.Glob(sp + ".ccpulse-backup-*")
	if len(backups) != 1 {
		t.Fatalf("backups: %v", backups)
	}
	// A second install backs up the ccpulse settings; uninstall must still restore the original.
	run(t, "", "install", "--settings", sp)
	if _, errs, code := run(t, "", "uninstall", "--settings", sp); code != 0 {
		t.Fatal(errs)
	}
	var m map[string]any
	b, _ = os.ReadFile(sp)
	json.Unmarshal(b, &m)
	if sl, _ := m["statusLine"].(map[string]any); sl["command"] != "~/bin/old-line" || m["model"] != "opus" {
		t.Errorf("uninstall restore: %s", b)
	}
	if _, _, code := run(t, "", "uninstall", "--settings", sp); code == 0 {
		t.Error("uninstall touched a non-ccpulse statusLine")
	}

	// No previous statusLine: uninstall removes the key; a missing file is created by install.
	sp2 := filepath.Join(home, "sub", "settings.json")
	if _, errs, code := run(t, "", "install", "--settings", sp2); code != 0 {
		t.Fatal(errs)
	}
	run(t, "", "uninstall", "--settings", sp2)
	b, _ = os.ReadFile(sp2)
	if bytes.Contains(b, []byte("statusLine")) {
		t.Errorf("statusLine left behind: %s", b)
	}
	// Invalid JSON is never overwritten.
	os.WriteFile(sp2, []byte("{oops"), 0o644)
	if _, _, code := run(t, "", "install", "--settings", sp2); code == 0 {
		t.Error("install overwrote invalid JSON")
	}
}

func TestInstallQuotingSymlinkAndRename(t *testing.T) {
	home := setup(t)
	exe := "/Users/First Last/bin/ccp"
	exePath = func() (string, error) { return exe, nil }
	// A dotfiles-managed settings.json is a symlink: the real file changes, the link stays.
	real := filepath.Join(home, "dot", "settings.json")
	os.MkdirAll(filepath.Dir(real), 0o755)
	os.WriteFile(real, []byte(`{"model":"opus"}`), 0o644)
	sp := filepath.Join(home, "settings.json")
	if err := os.Symlink(real, sp); err != nil {
		t.Skip(err)
	}
	if _, errs, code := run(t, "", "install", "--settings", sp); code != 0 {
		t.Fatal(errs)
	}
	if fi, _ := os.Lstat(sp); fi.Mode()&os.ModeSymlink == 0 {
		t.Error("install replaced the symlink")
	}
	var m map[string]any
	b, _ := os.ReadFile(real)
	json.Unmarshal(b, &m)
	sl, _ := m["statusLine"].(map[string]any)
	if sl["command"] != "'/Users/First Last/bin/ccp'" {
		t.Errorf("command not shell-quoted: %v", sl["command"])
	}
	// The binary is not named ccpulse; uninstall must still recognise its own install.
	if _, errs, code := run(t, "", "uninstall", "--settings", sp); code != 0 {
		t.Fatal(errs)
	}
	if b, _ := os.ReadFile(real); bytes.Contains(b, []byte("statusLine")) {
		t.Errorf("statusLine left behind: %s", b)
	}
	if got := shellQuote("/opt/it's/ccpulse"); got != `'/opt/it'\''s/ccpulse'` {
		t.Errorf("shellQuote: %s", got)
	}
}

func TestBench(t *testing.T) {
	setup(t)
	fx, _ := os.ReadFile("../../testdata/fixtures/normal.json")
	if out, _, code := run(t, string(fx), "--bench", "5"); code != 0 || !strings.HasPrefix(out, "n=5 p50=") {
		t.Errorf("bench: %q", out)
	}
}
