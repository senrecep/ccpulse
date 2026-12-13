package state

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestDirIsPrivate(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	want := filepath.Join(tmp, "ccpulse-"+strconv.Itoa(os.Getuid()))
	// A loose mode left by someone (or an old umask) is tightened.
	os.Mkdir(want, 0o777)
	os.Chmod(want, 0o777)
	if d := Dir(); d != want {
		t.Fatalf("Dir() = %q, want %q", d, want)
	}
	if fi, _ := os.Stat(want); fi.Mode().Perm() != 0o700 {
		t.Errorf("mode %v, want 0700", fi.Mode().Perm())
	}
	// A planted symlink is never followed.
	os.RemoveAll(want)
	os.Symlink(t.TempDir(), want)
	if d := Dir(); d != "" {
		t.Errorf("symlinked dir accepted: %q", d)
	}
}
