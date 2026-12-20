// Package store keeps the Cairo runtimes the CLI installed, one for each
// release and PHP, under $CAIRO_HOME (~/.cairo): runtimes/v0.18.0/php8.4/cairo-runtime.
package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"golang.org/x/mod/semver"

	"github.com/cairophp/cli/internal/atomicfile"
	"github.com/cairophp/cli/internal/attest"
	"github.com/cairophp/cli/internal/lock"
	"github.com/cairophp/cli/internal/release"
)

// Binary is the runtime's file name.
const Binary = "cairo-runtime"

// maxBinary bounds a runtime's download.
const maxBinary = 512 << 20

// Home is the CLI's directory: $CAIRO_HOME, or .cairo in the user's home.
func Home() (string, error) {
	if h := os.Getenv("CAIRO_HOME"); h != "" {
		return filepath.Abs(h)
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("no home directory for the runtimes (set CAIRO_HOME): %w", err)
	}
	return filepath.Join(h, ".cairo"), nil
}

// Platform is the release's name of this machine: linux-amd64.
func Platform() string { return runtime.GOOS + "-" + runtime.GOARCH }

// Native says whether this machine runs a runtime itself; elsewhere it runs
// in Docker. CAIRO_RUNTIME=docker asks for Docker on Linux too.
func Native() bool {
	return runtime.GOOS == "linux" && os.Getenv("CAIRO_RUNTIME") != "docker"
}

// Path is where the runtime of release tag for PHP php is.
func Path(home, tag, php string) string {
	return filepath.Join(home, "runtimes", tag, "php"+php, Binary)
}

// Ensure returns the path of the runtime the lock names for this machine,
// downloading it first when it is not there.
func Ensure(ctx context.Context, c *release.Client, k *attest.Checker, l *lock.Lock, progress io.Writer) (string, error) {
	home, err := Home()
	if err != nil {
		return "", err
	}
	path := Path(home, l.Cairo, l.PHP)
	asset, ok := l.Assets[Platform()]
	if !ok {
		return "", fmt.Errorf("Cairo %s has no runtime for %s", l.Cairo, Platform())
	}
	if info, err := os.Stat(path); err == nil {
		return path, checkOnce(path, info, asset.SHA256)
	}
	fmt.Fprintf(progress, "Downloading Cairo %s for PHP %s (%s)\n", strings.TrimPrefix(l.Cairo, "v"), l.PHP, asset.Name)
	ctx, cancel := context.WithTimeout(ctx, release.Timeout)
	defer cancel()
	// The download has the runtime's path only once it was checked and can
	// run: a file that is there is taken for the runtime by its sum alone.
	next := path + ".next"
	if err := c.Fetch(ctx, release.Runtime, l.Cairo, asset.Name, asset.SHA256, next, maxBinary); err != nil {
		return "", err
	}
	err = k.File(ctx, release.Runtime, l.Cairo, asset.Name, next)
	if err == nil {
		err = os.Chmod(next, 0o755)
	}
	if err == nil {
		err = os.Rename(next, path)
	}
	if err != nil {
		os.Remove(next)
		return "", err
	}
	return path, nil
}

// checkOnce checks the runtime at path against the lock the first time a
// lock names it, and again whenever the file or the sum changes: a marker
// beside the file remembers the sum, size and time it was checked with, so
// a command does not read a hundred megabytes each time.
func checkOnce(path string, info os.FileInfo, sum string) error {
	seen := fmt.Sprintf("%s %d %d\n", strings.ToLower(sum), info.Size(), info.ModTime().UnixNano())
	marker := path + ".checked"
	if b, err := os.ReadFile(marker); err == nil && string(b) == seen {
		return nil
	}
	if err := CheckSum(path, sum); err != nil {
		return err
	}
	return atomicfile.Write(marker, []byte(seen), 0o644)
}

// Check says whether the runtime at path is the file the lock names.
func Check(path string, l *lock.Lock) error {
	asset, ok := l.Assets[Platform()]
	if !ok {
		return fmt.Errorf("the lock names no runtime for %s", Platform())
	}
	return CheckSum(path, asset.SHA256)
}

// CheckSum says whether the file at path has the SHA-256 sum.
func CheckSum(path, sum string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); !strings.EqualFold(got, sum) {
		return fmt.Errorf("%s has SHA-256 %s, the lock says %s: remove it and run cairo install", path, got, sum)
	}
	return nil
}

// Runtime is a runtime in the store.
type Runtime struct {
	Tag  string // v0.18.0
	PHP  string // 8.4
	Path string
}

// Installed lists the runtimes in the store, oldest first.
func Installed() ([]Runtime, error) {
	home, err := Home()
	if err != nil {
		return nil, err
	}
	tags, err := os.ReadDir(filepath.Join(home, "runtimes"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Runtime
	for _, t := range tags {
		phps, _ := os.ReadDir(filepath.Join(home, "runtimes", t.Name()))
		for _, p := range phps {
			php, ok := strings.CutPrefix(p.Name(), "php")
			path := Path(home, t.Name(), php)
			if _, err := os.Stat(path); ok && err == nil && semver.IsValid(t.Name()) {
				out = append(out, Runtime{Tag: t.Name(), PHP: php, Path: path})
			}
		}
	}
	slices.SortStableFunc(out, func(a, b Runtime) int {
		if c := semver.Compare(a.Tag, b.Tag); c != 0 {
			return c
		}
		return semver.Compare("v"+a.PHP, "v"+b.PHP)
	})
	return out, nil
}
