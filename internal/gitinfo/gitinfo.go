// Package gitinfo shows git status without running git on the render path: renders read a small
// cache file and, when it is stale, start a detached `ccpulse refresh-git <root> <timeout-seconds>` to rewrite it.
package gitinfo

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/senrecep/ccpulse/internal/state"
)

type Info struct {
	Root, GitDir, Branch     string
	Mod, Untr, Ahead, Behind int
}

// Options controls cache freshness and the background refresh.
type Options struct {
	TTL, LockStale, RefreshTimeout time.Duration
}

// Spawn starts background refreshes; tests turn it off.
var Spawn = true

// FindRepo walks up from dir to the nearest .git, resolving worktree "gitdir:" files.
func FindRepo(dir string) (root, gitdir string) {
	for d := dir; d != ""; {
		p := filepath.Join(d, ".git")
		if fi, err := os.Stat(p); err == nil {
			if fi.IsDir() {
				return d, p
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return "", ""
			}
			g, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir:")
			if !ok {
				return "", ""
			}
			g = strings.TrimSpace(g)
			if !filepath.IsAbs(g) {
				g = filepath.Join(d, g)
			}
			return d, g
		}
		parent := filepath.Dir(d)
		if parent == d {
			break
		}
		d = parent
	}
	return "", ""
}

// ReadHEAD returns the branch name, or a short sha when detached.
func ReadHEAD(gitdir string) string {
	b, err := os.ReadFile(filepath.Join(gitdir, "HEAD"))
	if err != nil {
		return ""
	}
	s := strings.TrimSpace(string(b))
	if ref, ok := strings.CutPrefix(s, "ref: "); ok {
		return strings.TrimPrefix(ref, "refs/heads/")
	}
	return s[:min(len(s), 7)]
}

// CachePath is the status cache for a repo root, or "" when there is no safe cache dir.
func CachePath(root string) string {
	d := state.Dir()
	if d == "" {
		return ""
	}
	return filepath.Join(d, "git-"+state.Sha8(root)+".txt")
}

// Load returns cached status (stale-while-revalidate) and kicks a detached refresh when needed.
func Load(cwd string, now time.Time, opt Options) *Info {
	root, gitdir := FindRepo(cwd)
	if root == "" {
		return nil
	}
	g := &Info{Root: root, GitDir: gitdir}
	cache := CachePath(root)
	if cache == "" {
		g.Branch = ReadHEAD(gitdir)
		return g
	}
	cfi, cerr := os.Stat(cache)
	stale := cerr != nil || now.Sub(cfi.ModTime()) > opt.TTL
	headMoved := false
	if cerr == nil {
		for _, f := range []string{"HEAD", "index"} {
			if fi, err := os.Stat(filepath.Join(gitdir, f)); err == nil && fi.ModTime().After(cfi.ModTime()) {
				stale = true
				headMoved = headMoved || f == "HEAD"
			}
		}
	}
	if stale && Spawn {
		spawnRefresh(root, cache, opt)
	}
	if b, err := os.ReadFile(cache); err == nil {
		lines := strings.SplitN(string(b), "\n", 3)
		if len(lines) >= 2 {
			g.Branch = lines[0]
			if headMoved { // checkout: the branch is one cheap file read; only counts wait for the refresh
				g.Branch = ReadHEAD(gitdir)
			}
			fmt.Sscanf(lines[1], "%d %d %d %d", &g.Mod, &g.Untr, &g.Ahead, &g.Behind)
			return g
		}
	}
	g.Branch = ReadHEAD(gitdir)
	return g
}

func spawnRefresh(root, cache string, opt Options) {
	lock := cache + ".lock"
	os.MkdirAll(filepath.Dir(lock), 0o700)
	f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		// A refresh that died leaves its lock behind; reclaim it once it is old enough.
		if fi, e := os.Stat(lock); e == nil && time.Since(fi.ModTime()) > opt.LockStale {
			os.Remove(lock)
			f, err = os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		}
		if err != nil {
			return
		}
	}
	f.Close()
	exe, err := os.Executable()
	if err != nil {
		os.Remove(lock)
		return
	}
	// The timeout travels as an argument: the child would not see a --config the parent was given.
	cmd := exec.Command(exe, "refresh-git", root, strconv.Itoa(int(opt.RefreshTimeout/time.Second)))
	detach(cmd) // survive Claude Code killing the render's process group
	if cmd.Start() != nil {
		os.Remove(lock)
		return
	}
	cmd.Process.Release()
}

// Refresh runs git status for root and rewrites its cache. It is the `refresh-git` subcommand.
func Refresh(root string, timeout time.Duration) {
	cache := CachePath(root)
	if cache == "" {
		return
	}
	defer os.Remove(cache + ".lock")
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	// core.fsmonitor in a hostile repo's .git/config would run a command on every status;
	// git's own safe.directory check already refuses repos owned by other users.
	out, err := exec.CommandContext(ctx, "git", "-C", root, "-c", "core.fsmonitor=false",
		"--no-optional-locks", "status", "--porcelain=v2", "-b").Output()
	if err != nil {
		return
	}
	g := ParsePorcelain(string(out))
	state.WriteAtomic(cache, fmt.Appendf(nil, "%s\n%d %d %d %d\n", g.Branch, g.Mod, g.Untr, g.Ahead, g.Behind))
}

// ParsePorcelain reads `git status --porcelain=v2 -b`.
func ParsePorcelain(out string) Info {
	var g Info
	oid := ""
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, "# branch.head "):
			g.Branch = line[len("# branch.head "):]
		case strings.HasPrefix(line, "# branch.oid "):
			oid = line[len("# branch.oid "):]
		case strings.HasPrefix(line, "# branch.ab "):
			fmt.Sscanf(line[len("# branch.ab "):], "+%d -%d", &g.Ahead, &g.Behind)
		case strings.HasPrefix(line, "? "):
			g.Untr++
		case len(line) > 1 && line[1] == ' ' && (line[0] == '1' || line[0] == '2' || line[0] == 'u'):
			g.Mod++
		}
	}
	if g.Branch == "(detached)" && len(oid) >= 7 {
		g.Branch = oid[:7]
	}
	return g
}
