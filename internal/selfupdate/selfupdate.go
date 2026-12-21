// Package selfupdate replaces the running cairo command with the newest
// release of cairophp/cli (cairo upgrade --cli), checked against the
// release's SHA256SUMS.
package selfupdate

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/cairophp/cli/internal/attest"
	"github.com/cairophp/cli/internal/release"
)

const maxBinary = 256 << 20

// Asset is the release file of the CLI for this machine.
func Asset() string {
	name := "cairo-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return name
}

// Upgrade replaces the executable at exe with the newest CLI release when
// it is newer than current, and returns the tag it installed ("" when
// current is the newest).
func Upgrade(ctx context.Context, c *release.Client, k *attest.Checker, exe, current string, out io.Writer) (string, error) {
	rs, err := c.Releases(ctx, release.CLI)
	if err != nil {
		return "", err
	}
	tag, err := release.Resolve(rs, "")
	if err != nil {
		return "", err
	}
	if current != "dev" && !release.Newer(tag, "v"+strings.TrimPrefix(current, "v")) {
		return "", nil
	}
	sums, err := c.Sums(ctx, release.CLI, tag)
	if err != nil {
		return "", err
	}
	asset := Asset()
	sum, ok := sums[asset]
	if !ok {
		return "", fmt.Errorf("cairophp/cli %s has no build for %s/%s", tag, runtime.GOOS, runtime.GOARCH)
	}
	fmt.Fprintf(out, "Downloading the cairo CLI %s (%s)\n", strings.TrimPrefix(tag, "v"), asset)
	ctx, cancel := context.WithTimeout(ctx, release.Timeout)
	defer cancel()
	next := filepath.Join(filepath.Dir(exe), "."+filepath.Base(exe)+".next")
	if err := c.Fetch(ctx, release.CLI, tag, asset, sum, next, maxBinary); err != nil {
		return "", err
	}
	if _, err := k.File(ctx, release.CLI, tag, asset, next); err != nil {
		os.Remove(next)
		return "", err
	}
	if err := Replace(exe, next); err != nil {
		os.Remove(next)
		return "", err
	}
	return tag, nil
}

// Replace puts the file next in the place of the executable exe. A running
// executable cannot be written over on Windows, but it can be renamed: the
// old one is moved aside and removed at the CLI's next start (Clean).
func Replace(exe, next string) error {
	info, err := os.Stat(exe)
	if err != nil {
		return err
	}
	if err := os.Chmod(next, info.Mode().Perm()|0o111); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		old := exe + ".old"
		os.Remove(old)
		if err := os.Rename(exe, old); err != nil {
			return err
		}
		if err := os.Rename(next, exe); err != nil {
			os.Rename(old, exe)
			return err
		}
		return nil
	}
	return os.Rename(next, exe)
}

// Clean removes what Replace moved aside on Windows.
func Clean(exe string) {
	if runtime.GOOS == "windows" {
		os.Remove(exe + ".old")
	}
}
