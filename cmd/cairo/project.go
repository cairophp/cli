package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/cairophp/cairo/config"
	"github.com/cairophp/cli/internal/attest"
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
	// CAIRO_CONFIG names the file, as it does for the runtime: no walk.
	path := os.Getenv("CAIRO_CONFIG")
	named := path != ""
	var err error
	if named {
		path, err = filepath.Abs(path)
	} else {
		path, err = findConfig(".", os.Lstat)
	}
	if err != nil {
		return nil, err
	}
	if path == "" {
		return nil, errNoProject
	}
	if err := ownFile(lock.Path(path)); err != nil {
		return nil, err
	}
	data, err := readOwn(path)
	if err != nil && named {
		return nil, fmt.Errorf("CAIRO_CONFIG: %w", err)
	}
	if err != nil {
		return nil, err
	}
	f, err := config.Parse(path, data, os.LookupEnv)
	if err != nil {
		return nil, err
	}
	return &project{dir: filepath.Dir(f.Path), file: f}, nil
}

// findConfig is the cairo.yml in dir or the directories above it, as git
// finds .git, among those that this user or root owns: the walk stops at a
// directory of another user's, or one that others may write and that is
// not this user's (/tmp, a shared /srv), and a cairo.yml of another user's,
// or a link to one that another user made, is an error. There, another
// user's file would choose the runtime that runs as you. A cairo.yml in a
// directory of root's that others may write is an error that says so:
// CAIRO_CONFIG names it. The walk goes up the directories as they are, not
// as links name them. lstat is os.Lstat.
func findConfig(dir string, lstat func(string) (os.FileInfo, error)) (string, error) {
	dir, err := filepath.Abs(dir)
	if err == nil {
		dir, err = filepath.EvalSymlinks(dir)
	}
	if err != nil {
		return "", err
	}
	for {
		info, err := lstat(dir)
		if err != nil || !info.IsDir() {
			return "", nil
		}
		path := filepath.Join(dir, config.Name)
		if !trustedDir(info) {
			if _, err := lstat(path); err == nil && sharedDir(info) {
				return "", fmt.Errorf("%s is in a folder that others may write (%s %v): the CLI does not use it there; CAIRO_CONFIG=%s uses it, when it is yours or root's", path, dir, info.Mode().Perm(), path)
			}
			return "", nil
		}
		if info, err := lstat(path); err == nil && (info.Mode().IsRegular() || info.Mode()&fs.ModeSymlink != 0) {
			if !trusted(info) {
				return "", fmt.Errorf("%s belongs to another user: the CLI does not use it", path)
			}
			if info.Mode()&fs.ModeSymlink != 0 {
				info, err = os.Stat(path)
			}
			if err == nil && info.Mode().IsRegular() {
				return path, nil
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", nil
		}
		dir = parent
	}
}

// maxFile is the most the CLI reads of cairo.yml or cairo.lock, as cairo does.
const maxFile = 1 << 20

// readOwn reads the file at path when it is a file of this user's or root's,
// as openOwn opens it.
func readOwn(path string) ([]byte, error) {
	f, err := openOwn(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err == nil && len(data) > maxFile {
		err = fmt.Errorf("%s: larger than %d bytes", path, maxFile)
	}
	return data, err
}

// ownFile refuses a file at path that another user owns; none is fine.
func ownFile(path string) error {
	f, err := openOwn(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return f.Close()
}

// readLock is cairo.lock, read as cairo.yml is; none is (nil, nil).
func (p *project) readLock() (*lock.Lock, error) {
	data, err := readOwn(p.lockPath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	l, err := lock.Decode(p.lockPath(), data)
	if err != nil {
		return nil, err
	}
	return l, pinImages(l)
}

// pinImages names the images of a release from before attestations by the
// digests they were published with, where the lock names them by their tag
// alone: that is what runs, with no registry asked. A digest that the lock
// names is left for the check to compare.
func pinImages(l *lock.Lock) error {
	if !strings.Contains(l.Image, "@") {
		image, err := attest.PinnedImage(release.Runtime, l.Cairo, l.Image)
		if err != nil {
			return err
		}
		l.Image = image
	}
	for _, kind := range lock.ImageKinds {
		tagged := l.Tagged(kind)
		if image, err := attest.PinnedImage(release.Runtime, l.Cairo, tagged); err == nil && image != tagged && l.Images[kind] == "" {
			if l.Images == nil {
				l.Images = map[string]string{}
			}
			l.Images[kind] = image
		}
	}
	return nil
}

func (p *project) yml() string      { return p.file.Path }
func (p *project) lockPath() string { return lock.Path(p.file.Path) }

// locked is the release the app runs on: cairo.lock, or, where there is
// none or it no longer is what cairo.yml asks for, the release cairo.yml
// names now, written to cairo.lock.
func (c *cli) locked(ctx context.Context, p *project) (*lock.Lock, error) {
	l, err := p.readLock()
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
	// A release from before attestations: its images by their pins.
	if pinned, _ := attest.PinnedImage(release.Runtime, tag, l.Image); pinned != l.Image {
		return l, pinImages(l)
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
