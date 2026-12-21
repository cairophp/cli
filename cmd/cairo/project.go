package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/cairophp/cairo/config"
	"github.com/cairophp/cli/internal/lock"
	"github.com/cairophp/cli/internal/release"
)

// project is the app the CLI works on: the cairo.yml in the current
// directory or above it, as git finds .git.
type project struct {
	dir  string
	file *config.File
}

var errNoProject = errors.New("no cairo.yml here or above: cairo init writes one")

func findProject() (*project, error) {
	path, err := findConfig(".", os.Stat)
	if err != nil {
		return nil, err
	}
	if path == "" {
		return nil, errNoProject
	}
	if err := ownFile(lock.Path(path)); err != nil {
		return nil, err
	}
	f, err := config.Load(path)
	if err != nil {
		return nil, err
	}
	return &project{dir: filepath.Dir(f.Path), file: f}, nil
}

// findConfig is the cairo.yml in dir or the directories above it, as git
// finds .git, among those that this user or root owns: the walk stops at a
// directory of another user's, and a cairo.yml of another user's is an
// error. In /tmp, a shared /srv or a folder someone made at C:\, another
// user's file would choose the runtime that runs as you. stat is os.Stat.
func findConfig(dir string, stat func(string) (os.FileInfo, error)) (string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for {
		info, err := stat(dir)
		if err != nil || !trusted(info) {
			return "", nil
		}
		path := filepath.Join(dir, config.Name)
		if info, err := stat(path); err == nil && info.Mode().IsRegular() {
			if !trusted(info) {
				return "", fmt.Errorf("%s belongs to another user: the CLI does not use it", path)
			}
			return path, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", nil
		}
		dir = parent
	}
}

// ownFile refuses a file at path that another user owns; none is fine.
func ownFile(path string) error {
	if info, err := os.Stat(path); err == nil && !trusted(info) {
		return fmt.Errorf("%s belongs to another user: the CLI does not use it", path)
	}
	return nil
}

func (p *project) yml() string      { return p.file.Path }
func (p *project) lockPath() string { return lock.Path(p.file.Path) }

// locked is the release the app runs on: cairo.lock, or, where there is
// none or it no longer is what cairo.yml asks for, the release cairo.yml
// names now, written to cairo.lock.
func (c *cli) locked(ctx context.Context, p *project) (*lock.Lock, error) {
	l, err := lock.Read(p.lockPath())
	if err != nil {
		return nil, err
	}
	if l != nil && l.Follows(p.file.Cairo, p.file.PHP) {
		return l, nil
	}
	fresh, err := c.resolve(ctx, p.file.Cairo, p.file.PHP)
	if err != nil {
		return nil, err
	}
	c.keepPins(l, fresh)
	l = fresh
	if err := l.Write(p.lockPath()); err != nil {
		return nil, err
	}
	fmt.Fprintf(c.errw, "Locked Cairo %s for PHP %s in %s\n", bare(l.Cairo), l.PHP, lock.Name)
	return l, nil
}

// resolve makes the lock of the release that spec names ("" for the
// newest) for PHP php ("" for the newest that release has).
func (c *cli) resolve(ctx context.Context, spec, php string) (*lock.Lock, error) {
	rs, err := c.gh.Releases(ctx, release.Runtime)
	if err != nil {
		return nil, fmt.Errorf("the releases of Cairo: %w", err)
	}
	tag, err := release.Resolve(rs, spec)
	if err != nil {
		return nil, err
	}
	if release.Newer(lock.Oldest, tag) {
		return nil, lock.TooOld(tag)
	}
	sums, err := c.gh.Sums(ctx, release.Runtime, tag)
	if err != nil {
		return nil, err
	}
	if php == "" {
		if php, err = lock.NewestPHP(sums); err != nil {
			return nil, err
		}
	}
	l, err := lock.For(tag, php, sums)
	if err != nil {
		return nil, err
	}
	// The image runs the app where the runtime cannot (macOS, Windows): by
	// its digest, the same bytes on every machine, as the binaries are, and
	// the one its attestation names. Only 0.18.0's may be locked by its tag.
	attested := release.Newer(tag, lock.Oldest)
	if digest, err := c.gh.ImageDigest(ctx, l.Image); err == nil {
		l.Image += "@" + digest
	} else if attested {
		return nil, fmt.Errorf("the digest of %s could not be read (%v): run the command again where the registry answers", l.Image, err)
	} else {
		fmt.Fprintf(c.errw, "The image is locked by its tag: its digest could not be read (%v)\n", err)
	}
	// The native image and the builders the same way. A release before the
	// builders has none of them, so one that is missing is no warning.
	for _, kind := range lock.ImageKinds {
		image := l.Tagged(kind)
		if digest, err := c.gh.ImageDigest(ctx, image); err == nil {
			if l.Images == nil {
				l.Images = map[string]string{}
			}
			l.Images[kind] = image + "@" + digest
		} else if errors.Is(err, release.ErrNoSuchImage) {
			continue
		} else if attested {
			return nil, fmt.Errorf("the digest of %s could not be read (%v): run the command again where the registry answers", image, err)
		} else {
			fmt.Fprintf(c.errw, "%s is locked by its tag: its digest could not be read (%v)\n", image, err)
		}
	}
	return l, nil
}

// bare is a tag without its v: 0.18.0.
func bare(tag string) string { return strings.TrimPrefix(tag, "v") }

// exists says whether path is there.
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
