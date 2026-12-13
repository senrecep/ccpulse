package gitinfo

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWorktreeAndCache(t *testing.T) {
	Spawn = false
	t.Setenv("TMPDIR", t.TempDir())
	opt := Options{TTL: 5 * time.Second, LockStale: 10 * time.Second}
	dir := t.TempDir()
	main := filepath.Join(dir, "main", ".git", "worktrees", "wt1")
	os.MkdirAll(main, 0o755)
	os.WriteFile(filepath.Join(main, "HEAD"), []byte("ref: refs/heads/feat/hud\n"), 0o644)
	wt := filepath.Join(dir, "wt1", "sub")
	os.MkdirAll(wt, 0o755)
	os.WriteFile(filepath.Join(dir, "wt1", ".git"), []byte("gitdir: ../main/.git/worktrees/wt1\n"), 0o644)
	root, gd := FindRepo(wt)
	if root != filepath.Join(dir, "wt1") || gd != main {
		t.Fatalf("root=%s gitdir=%s", root, gd)
	}
	if g := Load(wt, time.Now(), opt); g == nil || g.Branch != "feat/hud" {
		t.Errorf("branch from HEAD: %+v", g)
	}
	// A checkout after the cache was written shows the new branch at once.
	os.MkdirAll(filepath.Dir(CachePath(root)), 0o700)
	os.WriteFile(CachePath(root), []byte("feat/hud\n1 0 0 0\n"), 0o600)
	past := time.Now().Add(-time.Minute)
	os.Chtimes(CachePath(root), past, past)
	os.WriteFile(filepath.Join(main, "HEAD"), []byte("ref: refs/heads/other\n"), 0o644)
	if g := Load(wt, time.Now(), opt); g == nil || g.Branch != "other" || g.Mod != 1 {
		t.Errorf("branch after checkout: %+v", g)
	}
}

func TestParsePorcelain(t *testing.T) {
	g := ParsePorcelain("# branch.oid abcdef1234\n# branch.head (detached)\n# branch.ab +2 -1\n1 .M N... 1 2 3 a b f\n2 R. N... x\nu UU x\n? new.txt\n? b\n")
	if g.Branch != "abcdef1" || g.Mod != 3 || g.Untr != 2 || g.Ahead != 2 || g.Behind != 1 {
		t.Errorf("porcelain: %+v", g)
	}
}
