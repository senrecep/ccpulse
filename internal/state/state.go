// Package state holds small helpers for ccpulse's on-disk scratch files under $TMPDIR/ccpulse-<uid>.
package state

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Dir is where caches, locks and dedupe markers live: a per-user directory under $TMPDIR. On a
// shared /tmp another user could pre-create it and plant files ccpulse trusts, so it must be a real
// directory owned by us with no group or other access. Dir returns "" when it is not; callers then
// skip caching.
func Dir() string {
	d := filepath.Join(os.TempDir(), "ccpulse-"+strconv.Itoa(os.Getuid()))
	if err := os.MkdirAll(d, 0o700); err != nil {
		return ""
	}
	fi, err := os.Lstat(d)
	if err != nil || !fi.IsDir() || !ownedByMe(fi) {
		return ""
	}
	if fi.Mode().Perm()&0o077 != 0 && os.Chmod(d, 0o700) != nil {
		return ""
	}
	return d
}

// Sha8 is a short stable hash used to key files by path or URL.
func Sha8(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:4])
}

// Home returns the user's home directory or "".
func Home() string { h, _ := os.UserHomeDir(); return h }

// Truthy treats "", "0" and "false" as off.
func Truthy(v string) bool { return v != "" && v != "0" && !strings.EqualFold(v, "false") }

// WriteAtomic writes b to path via a temp file and rename, so readers never see a torn file.
// The result has mode 0600; callers that need another mode chmod afterwards.
func WriteAtomic(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(b)
	cerr := tmp.Close()
	if werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Rename(tmp.Name(), path)
	}
	if werr != nil {
		os.Remove(tmp.Name())
	}
	return werr
}

// SafeID keeps ids usable as a single path component.
func SafeID(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return -1
	}, s)
}
