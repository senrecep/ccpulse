// Package cli implements the ccpulse command line: rendering from stdin plus the init, config,
// doctor, preview, install, uninstall, version and refresh-git subcommands.
package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/senrecep/ccpulse/internal/account"
	"github.com/senrecep/ccpulse/internal/config"
	"github.com/senrecep/ccpulse/internal/gitinfo"
	"github.com/senrecep/ccpulse/internal/input"
	"github.com/senrecep/ccpulse/internal/relay"
	"github.com/senrecep/ccpulse/internal/render"
)

// Env carries the process environment so tests can run commands in-process.
type Env struct {
	Version  string
	Fixtures fs.FS // *.json demo payloads at the root
	Stdin    io.Reader
	Stdout   io.Writer
	Stderr   io.Writer
}

const usage = `ccpulse: a fast, configurable status line for Claude Code.

Usage:
  ccpulse                      render the status line from the JSON on stdin
  ccpulse init [--force]       write the default config file
  ccpulse config [--path]      print the effective config (or its path)
  ccpulse doctor               check config, account detection and Claude Code wiring
  ccpulse preview [name|file...] [--columns N]
                               render bundled demo payloads or your own JSON files
  ccpulse install [--dry-run] [--settings PATH]
                               set statusLine in Claude Code's settings.json
  ccpulse uninstall [--settings PATH]
                               restore the previous statusLine
  ccpulse --bench N            time N renders of the payload on stdin
  ccpulse version

Global flag: --config PATH (else $CCPULSE_CONFIG, $XDG_CONFIG_HOME/ccpulse/config.json,
~/.config/ccpulse/config.json).
`

// maxStdin caps the payload; Claude Code sends a few KB.
const maxStdin = 4 << 20

// Run executes one command and returns the exit code.
func Run(args []string, env Env) int {
	cfgFlag, args, err := takeValue(args, "--config")
	if err != nil {
		fmt.Fprintln(env.Stderr, err)
		return 2
	}
	cmd := ""
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "":
		return renderStdin(cfgFlag, env)
	case "init":
		return cmdInit(cfgFlag, args, env)
	case "config":
		return cmdConfig(cfgFlag, args, env)
	case "doctor":
		return cmdDoctor(cfgFlag, env)
	case "preview":
		return cmdPreview(cfgFlag, args, env)
	case "install":
		return cmdInstall(args, env)
	case "uninstall":
		return cmdUninstall(args, env)
	case "--bench", "bench":
		return cmdBench(cfgFlag, args, env)
	case "refresh-git":
		// refresh-git ROOT [TIMEOUT_SECONDS]; renders pass the timeout from their own config.
		if len(args) < 1 || len(args) > 2 {
			return 2
		}
		sec := 0
		if len(args) == 2 {
			sec, _ = strconv.Atoi(args[1])
		}
		if sec < 1 || sec > 120 {
			cfg, _ := config.Load(config.Path(cfgFlag))
			sec = cfg.Segments.Git.RefreshTimeoutSec
		}
		gitinfo.Refresh(args[0], time.Duration(sec)*time.Second)
		return 0
	case "version", "--version", "-v":
		fmt.Fprintln(env.Stdout, "ccpulse", env.Version)
		return 0
	case "help", "--help", "-h":
		fmt.Fprint(env.Stdout, usage)
		return 0
	}
	fmt.Fprintf(env.Stderr, "ccpulse: unknown command %q\n\n%s", cmd, usage)
	return 2
}

// takeValue removes "name VALUE" or "name=VALUE" from args.
func takeValue(args []string, name string) (string, []string, error) {
	val := ""
	var rest []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == name:
			if i+1 >= len(args) {
				return "", nil, fmt.Errorf("ccpulse: %s needs a value", name)
			}
			val = args[i+1]
			i++
		case strings.HasPrefix(a, name+"="):
			val = a[len(name)+1:]
		default:
			rest = append(rest, a)
		}
	}
	return val, rest, nil
}

// takeBool removes a boolean flag from args.
func takeBool(args []string, name string) (bool, []string) {
	n := len(args)
	args = slices.DeleteFunc(slices.Clone(args), func(a string) bool { return a == name })
	return len(args) != n, args
}

func noExtra(args []string, env Env) bool {
	if len(args) > 0 {
		fmt.Fprintf(env.Stderr, "ccpulse: unexpected argument %q\n", args[0])
		return false
	}
	return true
}

func renderStdin(cfgFlag string, env Env) int {
	data, _ := io.ReadAll(io.LimitReader(env.Stdin, maxStdin))
	cfg, _ := config.Load(config.Path(cfgFlag))
	in, err := input.Decode(data)
	done := make(chan struct{})
	if err == nil && cfg.Relay.Enabled {
		go func() { defer close(done); relay.Send(data, cfg.Relay) }()
	} else {
		close(done)
	}
	if err != nil {
		io.WriteString(env.Stdout, render.Minimal(in, cfg))
	} else {
		io.WriteString(env.Stdout, render.Safe(in, cfg))
	}
	<-done
	return 0
}

func cmdInit(cfgFlag string, args []string, env Env) int {
	force, args := takeBool(args, "--force")
	if !noExtra(args, env) {
		return 2
	}
	p := config.Path(cfgFlag)
	if _, err := os.Stat(p); err == nil && !force {
		fmt.Fprintf(env.Stderr, "ccpulse: %s already exists (use --force to overwrite)\n", p)
		return 1
	}
	c := config.Default()
	c.Schema = config.SchemaURL
	b, err := c.JSON()
	if err == nil {
		err = os.MkdirAll(filepath.Dir(p), 0o755)
	}
	if err == nil {
		err = os.WriteFile(p, b, 0o644)
	}
	if err != nil {
		fmt.Fprintln(env.Stderr, "ccpulse:", err)
		return 1
	}
	fmt.Fprintln(env.Stdout, "wrote", p)
	return 0
}

func cmdConfig(cfgFlag string, args []string, env Env) int {
	onlyPath, args := takeBool(args, "--path")
	if !noExtra(args, env) {
		return 2
	}
	p := config.Path(cfgFlag)
	if onlyPath {
		fmt.Fprintln(env.Stdout, p)
		return 0
	}
	cfg, warns := config.Load(p)
	for _, w := range warns {
		fmt.Fprintln(env.Stderr, "warning:", w)
	}
	b, err := cfg.JSON()
	if err != nil {
		fmt.Fprintln(env.Stderr, "ccpulse:", err)
		return 1
	}
	env.Stdout.Write(b)
	return 0
}

func cmdDoctor(cfgFlag string, env Env) int {
	out := env.Stdout
	p := config.Path(cfgFlag)
	cfg, warns := config.Load(p)
	if data, err := os.ReadFile(p); err == nil {
		fmt.Fprintln(out, "config:   ", p)
		warns = append(warns, config.Unknown(data)...)
	} else {
		fmt.Fprintln(out, "config:   ", p, "(not found, using built-in defaults)")
	}
	slices.Sort(warns)
	warns = slices.Compact(warns)
	if len(warns) == 0 {
		fmt.Fprintln(out, "warnings:  none")
	}
	for _, w := range warns {
		fmt.Fprintln(out, "warning:  ", w)
	}

	a := account.Load(nil)
	auth := account.AuthKind(&input.Input{}, a.OAuth)
	private := cfg.Privacy.Enabled || truthyEnv("CCPULSE_PRIVATE")
	label, _ := account.Label(a, account.LabelOptions{
		Fallback: cfg.Segments.Account.LabelFallback, Map: cfg.Accounts, Private: private,
		HideEmail: cfg.Privacy.HideEmailDomain, HideOrg: cfg.Privacy.HideOrg,
	})
	fmt.Fprintln(out, "account:  ", account.ClaudeJSONPath())
	fmt.Fprintf(out, "           label %q, auth %s (from env only; live payloads with rate_limits mean a subscription)", render.Clean(label), auth)
	if plan := account.Plan(a.OAuth); plan != "" {
		fmt.Fprintf(out, ", plan %s", render.Clean(plan))
	}
	fmt.Fprintln(out)
	if k := a.Key(); k != "" {
		_, mapped := cfg.Accounts[k]
		fmt.Fprintf(out, "           account key %s (in accounts map: %v)\n", k, mapped)
	}

	sp := settingsPath("")
	fmt.Fprintln(out, "settings: ", sp)
	switch cmd, err := statusLineCommand(sp); {
	case err != nil:
		fmt.Fprintln(out, "           cannot read:", err)
	case cmd == "":
		fmt.Fprintln(out, "           no statusLine set; run `ccpulse install`")
	case runsCCPulse(cmd):
		fmt.Fprintln(out, "           statusLine runs", cmd)
	default:
		fmt.Fprintln(out, "           statusLine runs another command:", cmd)
	}

	if f, err := fs.ReadFile(env.Fixtures, "normal.json"); err == nil {
		ds := timeRenders(f, 200, func() *config.Config { c, _ := config.Load(p); return c })
		fmt.Fprintf(out, "render:    p50 %v, p95 %v in-process (demo payload, config load included)\n", ds[len(ds)/2], ds[len(ds)*95/100])
	}
	return 0
}

func truthyEnv(k string) bool {
	v := os.Getenv(k)
	return v != "" && v != "0" && !strings.EqualFold(v, "false")
}

func timeRenders(data []byte, n int, load func() *config.Config) []time.Duration {
	ds := make([]time.Duration, n)
	for i := range ds {
		t := time.Now()
		cfg := load()
		if in, err := input.Decode(data); err == nil {
			render.Safe(in, cfg)
		} else {
			render.Minimal(in, cfg)
		}
		ds[i] = time.Since(t)
	}
	slices.Sort(ds)
	return ds
}

func cmdBench(cfgFlag string, args []string, env Env) int {
	n := 100
	if len(args) > 0 {
		v, err := strconv.Atoi(args[0])
		if err != nil || v < 1 {
			fmt.Fprintln(env.Stderr, "ccpulse: --bench needs a positive count")
			return 2
		}
		n = v
	}
	data, _ := io.ReadAll(io.LimitReader(env.Stdin, maxStdin))
	p := config.Path(cfgFlag)
	ds := timeRenders(data, n, func() *config.Config { c, _ := config.Load(p); return c })
	fmt.Fprintf(env.Stdout, "n=%d p50=%v p95=%v max=%v\n", n, ds[n/2], ds[min(n-1, n*95/100)], ds[n-1])
	return 0
}

func cmdPreview(cfgFlag string, args []string, env Env) int {
	cols, args, err := takeValue(args, "--columns")
	if err != nil {
		fmt.Fprintln(env.Stderr, err)
		return 2
	}
	if cols != "" {
		if n, err := strconv.Atoi(cols); err != nil || n < 1 {
			fmt.Fprintln(env.Stderr, "ccpulse: --columns needs a positive number")
			return 2
		}
		os.Setenv("COLUMNS", cols)
	}
	if len(args) == 0 {
		names, _ := fs.Glob(env.Fixtures, "*.json")
		for _, n := range names {
			args = append(args, strings.TrimSuffix(n, ".json"))
		}
	}
	cfg, _ := config.Load(config.Path(cfgFlag))
	code := 0
	for _, a := range args {
		data, err := fs.ReadFile(env.Fixtures, path.Base(a)+".json")
		if strings.ContainsAny(a, "/.") || err != nil {
			data, err = os.ReadFile(a)
		}
		if err != nil {
			fmt.Fprintf(env.Stderr, "ccpulse: no fixture or file %q\n", a)
			code = 1
			continue
		}
		in, derr := input.Decode(data)
		out := render.Safe(in, cfg)
		if derr != nil {
			out = render.Minimal(in, cfg)
		}
		fmt.Fprintf(env.Stdout, "── %s (COLUMNS=%d)\n%s", strings.TrimSuffix(filepath.Base(a), ".json"), render.Columns(), out)
	}
	return code
}

// settingsPath is Claude Code's user settings file, honouring CLAUDE_CONFIG_DIR.
func settingsPath(flag string) string {
	if flag != "" {
		return flag
	}
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return filepath.Join(d, "settings.json")
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".claude", "settings.json")
}

func statusLineCommand(p string) (string, error) {
	m, _, err := readSettings(p)
	if err != nil {
		return "", err
	}
	sl, _ := m["statusLine"].(map[string]any)
	cmd, _ := sl["command"].(string)
	return cmd, nil
}

// readSettings decodes settings.json keeping numbers exact. A missing file is an empty object.
func readSettings(p string) (map[string]any, fs.FileMode, error) {
	data, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]any{}, 0o644, nil
	}
	if err != nil {
		return nil, 0, err
	}
	fi, err := os.Stat(p)
	if err != nil {
		return nil, 0, err
	}
	m := map[string]any{}
	if len(bytes.TrimSpace(data)) > 0 {
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.UseNumber()
		if err := dec.Decode(&m); err != nil {
			return nil, 0, fmt.Errorf("%s is not valid JSON: %w", p, err)
		}
		if m == nil {
			m = map[string]any{}
		}
	}
	return m, fi.Mode().Perm(), nil
}

func encodeSettings(m map[string]any) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	enc.Encode(m)
	return b.Bytes()
}

const backupMark = ".ccpulse-backup-"

// backup copies p next to itself with a timestamp; a missing file needs no backup.
func backup(p, mark string) (string, error) {
	data, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	dst := p + mark + time.Now().Format("20060102-150405.000000000")
	return dst, os.WriteFile(dst, data, 0o600)
}

func writeSettings(p string, m map[string]any, mode fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp := p + ".ccpulse-tmp"
	if err := os.WriteFile(tmp, encodeSettings(m), mode); err != nil {
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// exePath is the absolute path of the running binary; a variable so tests can fake it.
var exePath = func() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	return filepath.Abs(exe)
}

// shellQuote single-quotes p for the shell Claude Code runs statusLine.command with, unless it
// needs no quoting.
func shellQuote(p string) string {
	if p != "" && strings.Trim(p, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789/._-") == "" {
		return p
	}
	return "'" + strings.ReplaceAll(p, "'", `'\''`) + "'"
}

// runsCCPulse reports whether a statusLine command is ccpulse: by name, or the running binary's
// path (quoted or not) when it was installed under another name.
func runsCCPulse(cmd string) bool {
	if cmd == "" {
		return false
	}
	if strings.Contains(cmd, "ccpulse") {
		return true
	}
	exe, err := exePath()
	return err == nil && (cmd == exe || cmd == shellQuote(exe))
}

// resolveSettings follows a symlinked settings.json (dotfiles managers) so writes land in the real
// file instead of replacing the link.
func resolveSettings(flag string) string {
	p := settingsPath(flag)
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

func cmdInstall(args []string, env Env) int {
	dry, args := takeBool(args, "--dry-run")
	sp, args, err := takeValue(args, "--settings")
	if err != nil {
		fmt.Fprintln(env.Stderr, err)
		return 2
	}
	if !noExtra(args, env) {
		return 2
	}
	sp = resolveSettings(sp)
	exe, err := exePath()
	if err != nil {
		fmt.Fprintln(env.Stderr, "ccpulse:", err)
		return 1
	}
	command := shellQuote(exe)
	m, mode, err := readSettings(sp)
	if err != nil {
		fmt.Fprintln(env.Stderr, "ccpulse:", err)
		return 1
	}
	sl := map[string]any{"type": "command", "command": command, "padding": 0, "refreshInterval": 30}
	if dry {
		fmt.Fprintf(env.Stdout, "would set statusLine in %s to:\n%s", sp, encodeSettings(sl))
		return 0
	}
	bk, err := backup(sp, backupMark)
	if err == nil {
		m["statusLine"] = sl
		err = writeSettings(sp, m, mode)
	}
	if err != nil {
		fmt.Fprintln(env.Stderr, "ccpulse:", err)
		return 1
	}
	if bk != "" {
		fmt.Fprintln(env.Stdout, "backup:", bk)
	}
	fmt.Fprintf(env.Stdout, "statusLine in %s now runs %s\n", sp, command)
	return 0
}

func cmdUninstall(args []string, env Env) int {
	sp, args, err := takeValue(args, "--settings")
	if err != nil {
		fmt.Fprintln(env.Stderr, err)
		return 2
	}
	if !noExtra(args, env) {
		return 2
	}
	sp = resolveSettings(sp)
	m, mode, err := readSettings(sp)
	if err != nil {
		fmt.Fprintln(env.Stderr, "ccpulse:", err)
		return 1
	}
	sl, _ := m["statusLine"].(map[string]any)
	if cmd, _ := sl["command"].(string); !runsCCPulse(cmd) {
		fmt.Fprintf(env.Stderr, "ccpulse: statusLine in %s does not run ccpulse; leaving it alone\n", sp)
		return 1
	}
	// The newest backup whose statusLine is not ccpulse holds what the user had before installing.
	prev, found := any(nil), false
	backups, _ := filepath.Glob(sp + backupMark + "*")
	slices.Sort(backups)
	for _, b := range slices.Backward(backups) {
		bm, _, err := readSettings(b)
		if err != nil {
			continue
		}
		v, ok := bm["statusLine"]
		bsl, _ := v.(map[string]any)
		if cmd, _ := bsl["command"].(string); runsCCPulse(cmd) {
			continue
		}
		prev, found = v, ok
		break
	}
	if _, err := backup(sp, ".ccpulse-uninstall-"); err != nil {
		fmt.Fprintln(env.Stderr, "ccpulse:", err)
		return 1
	}
	if found {
		m["statusLine"] = prev
	} else {
		delete(m, "statusLine")
	}
	if err := writeSettings(sp, m, mode); err != nil {
		fmt.Fprintln(env.Stderr, "ccpulse:", err)
		return 1
	}
	if found {
		fmt.Fprintln(env.Stdout, "restored the previous statusLine in", sp)
	} else {
		fmt.Fprintln(env.Stdout, "removed statusLine from", sp)
	}
	return 0
}
