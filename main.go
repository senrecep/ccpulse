// Command ccpulse is a fast, configurable status line for Claude Code.
package main

import (
	"embed"
	"io/fs"
	"os"
	"runtime/debug"

	"github.com/senrecep/ccpulse/internal/cli"
)

// version is set at release time with -ldflags "-X main.version=v1.2.3".
var version = "dev"

//go:embed testdata/fixtures/*.json
var fixtures embed.FS

func main() {
	if version == "dev" {
		if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
			version = bi.Main.Version // go install github.com/senrecep/ccpulse@vX.Y.Z
		}
	}
	sub, _ := fs.Sub(fixtures, "testdata/fixtures")
	os.Exit(cli.Run(os.Args[1:], cli.Env{Version: version, Fixtures: sub, Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr}))
}
