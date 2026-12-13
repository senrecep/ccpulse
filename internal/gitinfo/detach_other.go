//go:build !unix

package gitinfo

import "os/exec"

func detach(*exec.Cmd) {}
