package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/cairophp/cairo/phpext"

	"github.com/cairophp/cli/internal/lock"
	"github.com/cairophp/cli/internal/scaffold"
)

// What an image of Cairo's says it can do, as its labels: a builder that
// builds in two steps (fetch, then the build with no network, as its own
// user) and with --extensions, and a Debian image that has cairo-ext.
const (
	buildLabel = "io.cairophp.cairo-build"
	extLabel   = "io.cairophp.cairo-ext"
)

// imageOptions are how an image of the app is made.
type imageOptions struct {
	debian  bool // on the official PHP image (Debian), which loads extensions as .so files
	scratch bool // FROM scratch: Cairo and the app, and nothing else
	strict  bool // a known vulnerability stops the build
}

// imageOf is what an image of the app is made of: the release's image,
// with Cairo's binary that the builder makes where cairo.yml's build: adds
// extensions or native functions; or, with --debian, the release's Debian
// image with the extensions built in it.
func (c *cli) imageOf(ctx context.Context, p *project, l *lock.Lock, o imageOptions) (scaffold.Image, error) {
	b := p.file.Build
	img := scaffold.Image{
		Version:  bare(l.Cairo),
		PHP:      l.PHP,
		Base:     l.Image,
		Composer: exists(filepath.Join(p.dir, "composer.json")),
		Laravel:  p.file.App.Framework == "laravel",
		Scratch:  o.scratch,
	}
	native := len(b.Go) > 0 || b.Rust != ""
	switch {
	case o.debian && o.scratch:
		return img, errors.New("--debian and --scratch: the Debian image is the official PHP image, with its shell and Debian's packages")
	case o.debian && native:
		return img, errors.New("cairo.yml's build: has native functions (go, rust), which the builder compiles into Cairo's static binary: the Debian image cannot have them")
	case o.debian:
		img.Base = l.NativeImage()
		img.Debian = scaffold.DebianFor(l.Extensions, o.strict)
		if img.Debian.Sources {
			if err := c.can(ctx, img.Base, extLabel, 1, "PECL, PIE and folder extensions"); err != nil {
				return img, err
			}
		}
	case len(l.Extensions) > 0 || native:
		r, err := c.runtimeOf(ctx, p, l, o.strict)
		img.Runtime = r
		return img, err
	}
	return img, nil
}

// runtimeOf is how the builder makes the app's runtime: in two steps, as
// its own user, where the builder says it can; a builder of an older
// release runs whole, as root, and builds native functions alone.
func (c *cli) runtimeOf(ctx context.Context, p *project, l *lock.Lock, strict bool) (*scaffold.Runtime, error) {
	b := p.file.Build
	r := &scaffold.Runtime{Builder: l.BuilderImage(b.Rust != ""), APK: b.APK}
	labels, err := c.gh.ImageLabels(ctx, r.Builder)
	if err != nil {
		return nil, fmt.Errorf("what the builder %s can do: %w", r.Builder, err)
	}
	level, _ := strconv.Atoi(labels[buildLabel])
	r.Legacy = level < 2
	if r.Legacy && (len(l.Extensions) > 0 || len(b.APK) > 0) {
		return nil, fmt.Errorf("the builder of Cairo %s builds no PHP extension: a newer release's does (cairo upgrade), or the Debian image (--debian)", bare(l.Cairo))
	}
	if r.Args, r.Copy, err = builderArgs(p, l); err != nil {
		return nil, err
	}
	if strict {
		r.Args = append(r.Args, "--strict")
	}
	return r, nil
}

// can refuses an image whose label says it cannot do what is asked.
func (c *cli) can(ctx context.Context, image, label string, level int, what string) error {
	labels, err := c.gh.ImageLabels(ctx, image)
	if err != nil {
		return fmt.Errorf("what the image %s can do: %w", image, err)
	}
	if n, _ := strconv.Atoi(labels[label]); n < level {
		return fmt.Errorf("%s needs a newer release of Cairo (cairo upgrade): its image %s cannot build them", what, image)
	}
	return nil
}

// builderArgs are the builder's arguments, with the app's files at /app:
// cairo.lock for the extensions it pins, a Go module at a version as it
// is, a directory of the app's (a Go module, the Rust package) by its path
// in there; and the app's files that the build reads, relative.
func builderArgs(p *project, l *lock.Lock) (args, files []string, err error) {
	if len(l.Extensions) > 0 {
		args, files = append(args, "--extensions", "/app/"+lock.Name), append(files, lock.Name)
		for _, e := range l.Extensions {
			if e.Kind() == phpext.Path {
				files = append(files, e.Path)
			}
		}
	}
	for _, m := range p.file.Build.Go {
		if strings.Contains(m, "@") && !strings.HasPrefix(m, ".") && !filepath.IsAbs(m) {
			args = append(args, "--with", m)
			continue
		}
		rel, err := inApp(p, m)
		if err != nil {
			return nil, nil, fmt.Errorf("build.go %q: %w", m, err)
		}
		args, files = append(args, "--with", "/app/"+rel), append(files, rel)
	}
	if dir := p.file.Build.Rust; dir != "" {
		rel, err := inApp(p, dir)
		if err != nil {
			return nil, nil, fmt.Errorf("build.rust %q: %w", dir, err)
		}
		args, files = append(args, "--with-rust", "/app/"+rel), append(files, rel)
	}
	return args, files, nil
}

// inApp is a directory of the app's, relative to it with slashes: a path
// that a Dockerfile copies as it is, with no pattern in it.
func inApp(p *project, dir string) (string, error) {
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(p.dir, dir)
	}
	rel, err := filepath.Rel(p.dir, dir)
	if err != nil || !filepath.IsLocal(rel) {
		return "", errors.New("a directory inside the app, which is all the build sees")
	}
	rel = filepath.ToSlash(rel)
	if err := phpext.CheckPath(rel); err != nil {
		return "", err
	}
	if !exists(dir) {
		return "", errors.New("no such directory")
	}
	return rel, nil
}

// byDigest is image by the digest its registry has for it now, so the
// Dockerfile builds from the same bytes until it is written again; the tag
// alone, with a word, where the registry cannot be read.
func (c *cli) byDigest(ctx context.Context, image string) string {
	digest, err := c.gh.ImageDigest(ctx, image)
	if err != nil {
		fmt.Fprintf(c.errw, "%s is named by its tag: its digest could not be read (%v)\n", image, err)
		return image
	}
	return image + "@" + digest
}
