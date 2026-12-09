package main

import (
	"fmt"
	"os"
	"runtime/debug"
	"strings"

	"github.com/cbrgm/tmux-agentizer/internal/cli"
)

const (
	devVersion = "dev"
	unknown    = "unknown"
)

// Injected at link time by the Makefile.
var (
	Version   = devVersion
	Revision  = unknown
	BuildDate = unknown
)

func main() {
	info, _ := debug.ReadBuildInfo()
	os.Exit(cli.Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, version(Version, Revision, BuildDate, info)))
}

// version describes the build. A binary made with go install carries no
// link-time values, so the same facts are taken from what the Go toolchain
// recorded.
func version(version, revision, date string, info *debug.BuildInfo) string {
	if info != nil {
		if m := info.Main.Version; version == devVersion && m != "" && m != "(devel)" {
			version = strings.TrimPrefix(m, "v")
		}
		for _, s := range info.Settings {
			switch {
			case s.Key == "vcs.revision" && revision == unknown:
				revision = s.Value[:min(7, len(s.Value))]
			case s.Key == "vcs.time" && date == unknown && len(s.Value) >= 10:
				date = strings.ReplaceAll(s.Value[:10], "-", "")
			}
		}
	}
	return fmt.Sprintf("%s (revision %s, built %s)", version, revision, date)
}
