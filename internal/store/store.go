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
	if exists(path) {
		return path, CheckOnce(ctx, k, l.Cairo, asset.Name, path, asset.SHA256)
	}
	fmt.Fprintf(progress, "Downloading Cairo %s for PHP %s (%s)\n", strings.TrimPrefix(l.Cairo, "v"), l.PHP, asset.Name)
	ctx, cancel := context.WithTimeout(ctx, release.Timeout)
	defer cancel()
	// The download has the runtime's path only once it was checked and can
	// run: a file that is there is taken for the runtime by its sum alone.
	if err := Download(ctx, c, k, l.Cairo, asset.Name, asset.SHA256, path, maxBinary, 0o755); err != nil {
		return "", err
	}
	return path, nil
}

// Download fetches asset of the runtime's release tag to path, with mode:
// to path.next first, which has path only once it was checked, so a file
// found at path was, whatever stopped a run. Its marker says so
// (CheckOnce).
func Download(ctx context.Context, c *release.Client, k *attest.Checker, tag, asset, sum, path string, max int64, mode os.FileMode) error {
	next := path + ".next"
	if err := c.Fetch(ctx, release.Runtime, tag, asset, sum, next, max); err != nil {
		return err
	}
	vouched, err := k.File(ctx, release.Runtime, tag, asset, next)
	if err == nil {
		err = os.Chmod(next, mode)
	}
	if err == nil {
		err = os.Rename(next, path)
	}
	if err != nil {
		os.Remove(next)
		return err
	}
	return mark(path, sum, vouched)
}

// CheckOnce checks the file at path, asset of the runtime's release tag,
// the first time it is used and again whenever it changes: its sum, and its
// attestation until one vouched for it. A marker beside the file remembers
// the sum, size and time it was checked with, and that it was attested, so
// a command does not read a hundred megabytes each time, and a file that
// was taken unattested (by CLI 0.1.1, or with CAIRO_REQUIRE_ATTESTATION=0)
// is checked again at its next use.
func CheckOnce(ctx context.Context, k *attest.Checker, tag, asset, path, sum string) error {
	seen, err := seenAs(path, sum)
	if err != nil {
		return err
	}
	b, _ := os.ReadFile(path + ".checked")
	if string(b) == seen+attested {
		return nil
	}
	if string(b) != seen {
		if err := CheckSum(path, sum); err != nil {
			return err
		}
	}
	vouched, err := k.File(ctx, release.Runtime, tag, asset, path)
	if err != nil {
		return fmt.Errorf("%w; remove %s to download it again", err, path)
	}
	return mark(path, sum, vouched)
}

// attested ends the marker of a file that an attestation vouched for.
const attested = "attested\n"

// seenAs is the marker of the file at path with sum, as it is now.
func seenAs(path, sum string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s %d %d\n", strings.ToLower(sum), info.Size(), info.ModTime().UnixNano()), nil
}

// mark writes the marker of the file at path, checked against sum.
func mark(path, sum string, vouched bool) error {
	seen, err := seenAs(path, sum)
	if err != nil {
		return err
	}
	if vouched {
		seen += attested
	}
	return atomicfile.Write(path+".checked", []byte(seen), 0o644)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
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

// ImageOnce checks image, of the runtime's release tag, the first time
// this machine runs it, and remembers one that an attestation vouched for:
// a marker in $CAIRO_HOME/images named by the release and the image, which
// names its digest. The first run of a release's image needs GitHub and
// Sigstore once.
func ImageOnce(ctx context.Context, k *attest.Checker, tag, image string) error {
	home, err := Home()
	if err != nil {
		return err
	}
	key := sha256.Sum256([]byte(tag + " " + image))
	marker := filepath.Join(home, "images", hex.EncodeToString(key[:]))
	if b, err := os.ReadFile(marker); err == nil && string(b) == attested {
		return nil
	}
	vouched, err := k.Image(ctx, release.Runtime, tag, image)
	if err != nil || !vouched {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(marker), 0o755); err != nil {
		return err
	}
	return atomicfile.Write(marker, []byte(attested), 0o644)
}
