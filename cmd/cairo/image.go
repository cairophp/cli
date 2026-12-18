package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/cairophp/cli/internal/lock"
	"github.com/cairophp/cli/internal/scaffold"
)

var errBothKinds = errors.New("cairo.yml's build: has PHP extensions and native functions (go, rust) both: " +
	"an app's own runtime is either Cairo's binary with its functions compiled in or the PHP image with its extensions, not both")

// imageOf is what an image of the app is made of: the release's image,
// the native image with the extensions of build:, or the release's image
// with a binary that the builder makes with the app's native functions.
func imageOf(p *project, l *lock.Lock) (scaffold.Image, error) {
	b := p.file.Build
	img := scaffold.Image{
		Version:    bare(l.Cairo),
		PHP:        l.PHP,
		Base:       l.Image,
		Composer:   exists(filepath.Join(p.dir, "composer.json")),
		Laravel:    p.file.App.Framework == "laravel",
		Extensions: b.Extensions,
		PECL:       b.PECL,
	}
	extensions := len(b.Extensions) > 0 || len(b.PECL) > 0
	native := len(b.Go) > 0 || b.Rust != ""
	if extensions && native {
		return img, errBothKinds
	}
	if extensions {
		img.Base = l.NativeImage()
	}
	if native {
		img.Builder = l.BuilderImage(b.Rust != "")
		args, err := builderArgs(p)
		if err != nil {
			return img, err
		}
		img.Build = args
	}
	return img, nil
}

// builderArgs are the builder's arguments for the app's native functions,
// with the app's directory as /app: a module at a version as it is, a
// directory of the app's as its path in there.
func builderArgs(p *project) ([]string, error) {
	var args []string
	for _, m := range p.file.Build.Go {
		if strings.Contains(m, "@") && !strings.HasPrefix(m, ".") && !filepath.IsAbs(m) {
			args = append(args, "--with", m)
			continue
		}
		dir, err := inApp(p, m)
		if err != nil {
			return nil, fmt.Errorf("build.go %q: %w", m, err)
		}
		args = append(args, "--with", dir)
	}
	if r := p.file.Build.Rust; r != "" {
		dir, err := inApp(p, r)
		if err != nil {
			return nil, fmt.Errorf("build.rust %q: %w", r, err)
		}
		args = append(args, "--with-rust", dir)
	}
	return args, nil
}

// inApp is the path in the container of a directory of the app.
func inApp(p *project, dir string) (string, error) {
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(p.dir, dir)
	}
	rel, err := filepath.Rel(p.dir, dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("a directory inside the app, which is all the build sees")
	}
	if !exists(dir) {
		return "", errors.New("no such directory")
	}
	return "/app/" + filepath.ToSlash(rel), nil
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
