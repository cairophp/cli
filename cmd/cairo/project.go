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
	path, err := config.Find(".")
	if err != nil {
		return nil, err
	}
	if path == "" {
		return nil, errNoProject
	}
	f, err := config.Load(path)
	if err != nil {
		return nil, err
	}
	return &project{dir: filepath.Dir(f.Path), file: f}, nil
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
	l, err = c.resolve(ctx, p.file.Cairo, p.file.PHP)
	if err != nil {
		return nil, err
	}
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
	sums, err := c.gh.Sums(ctx, release.Runtime, tag)
	if err != nil {
		return nil, err
	}
	if php == "" {
		if php, err = lock.NewestPHP(sums); err != nil {
			return nil, err
		}
	}
	return lock.For(tag, php, sums)
}

// bare is a tag without its v: 0.18.0.
func bare(tag string) string { return strings.TrimPrefix(tag, "v") }

// exists says whether path is there.
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
