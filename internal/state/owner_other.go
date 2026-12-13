//go:build !unix

package state

import "io/fs"

// shortcut: no owner check off unix; TempDir is per-user on Windows.
func ownedByMe(fs.FileInfo) bool { return true }
