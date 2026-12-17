package main

import (
	"context"
	"fmt"
	"runtime"

	"github.com/cairophp/cli/internal/lock"
)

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
