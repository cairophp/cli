package main

import (
	"context"
	"fmt"
	"runtime"
	"runtime/debug"

	"github.com/cairophp/cli/internal/lock"
	"golang.org/x/mod/semver"
)

func init() {
	info, _ := debug.ReadBuildInfo()
	version = builtVersion(version, info)
}

// builtVersion is the version that the release build set, or else the
// module's version that `go install ...@v0.1.1` records in the binary: such
// a build sets nothing, and would print "dev" and take any release for newer.
func builtVersion(set string, info *debug.BuildInfo) string {
	if set != "dev" || info == nil || !semver.IsValid(info.Main.Version) {
		return set
	}
	return info.Main.Version
}

// versionCommand prints the CLI's version, and the Cairo of the app here.
func versionCommand(_ context.Context, c *cli, args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("version takes no argument: %q", args[0])
	}
	fmt.Fprintf(c.out, "cairo CLI %s (%s/%s)\n", bare(version), runtime.GOOS, runtime.GOARCH)
	if p, err := findProject(); err == nil {
		if l, err := lock.Read(p.lockPath()); err == nil && l != nil {
			fmt.Fprintf(c.out, "Cairo %s, PHP %s (the app in %s)\n", bare(l.Cairo), l.PHP, p.dir)
		}
	}
	return nil
}
