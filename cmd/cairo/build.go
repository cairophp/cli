package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/cairophp/cli/internal/dockerrun"
	"github.com/cairophp/cli/internal/lock"
	"github.com/cairophp/cli/internal/release"
	"github.com/cairophp/cli/internal/scaffold"
)

// buildCommand makes the app's own runtime from cairo.yml's build: in
// Docker: Cairo's binary with the app's native functions in it (Go
// modules, a Rust library), or the PHP image with its extensions.
func buildCommand(ctx context.Context, c *cli, args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("build takes no argument: %q", args[0])
	}
	p, err := findProject()
	if err != nil {
		return err
	}
	l, err := c.locked(ctx, p)
	if err != nil {
		return err
	}
	if !needsBuild(p.file.Build) {
		if err := os.Remove(p.statePath(builtFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		fmt.Fprintln(c.out, "cairo.yml has no build: the app runs on the release's runtime")
		return nil
	}
	img, err := imageOf(p, l)
	if err != nil {
		return err
	}
	if _, err := exec.LookPath("docker"); err != nil {
		return errors.New("cairo build builds in Docker, and docker was not found")
	}
	// What the build starts from is the release's, checked as its runtime is.
	from := img.Base
	if img.Builder != "" {
		from = img.Builder
	}
	if err := c.attest.Image(ctx, release.Runtime, l.Cairo, from); err != nil {
		return err
	}
	b := &built{Kind: kindBinary, Inputs: inputsOf(l, p.file.Build), Cairo: l.Cairo, PHP: l.PHP}
	if img.Builder != "" {
		err = c.buildBinary(ctx, p, img)
	} else {
		b.Kind = kindImage
		b.Image, err = c.buildImage(ctx, p, l, img)
	}
	if err != nil {
		return err
	}
	return p.writeBuilt(b)
}

// buildBinary has the builder image write the app's runtime into .cairo.
func (c *cli) buildBinary(ctx context.Context, p *project, img scaffold.Image) error {
	if err := os.MkdirAll(filepath.Dir(p.statePath(builtBin)), 0o755); err != nil {
		return err
	}
	owner := ""
	if runtime.GOOS == "linux" {
		owner = strconv.Itoa(os.Getuid()) + ":" + strconv.Itoa(os.Getgid())
	}
	args := builderRun(p.dir, filepath.Dir(p.statePath(builtBin)), img, owner)
	fmt.Fprintf(c.errw, "Building the app's runtime with %s\n", img.Builder)
	if err := c.docker(ctx, nil, args...); err != nil {
		return err
	}
	fmt.Fprintf(c.out, "Built %s: cairo serve runs it\n", relTo(p.dir, p.statePath(builtBin)))
	return nil
}

// builderRun is the docker run of the builder for the app in dir, whose
// binary is written into bin. The app is read-only in there and bin alone
// is written: the builder runs the build scripts of the app's crates and
// modules, as root, and they have no business in the app's files (its
// .git/hooks, its vendor/). owner (uid:gid, on Linux) is given the binary.
func builderRun(dir, bin string, img scaffold.Image, owner string) []string {
	out := "/app/" + stateDir + "/" + builtBin
	args := []string{"run", "--rm", "-v", dir + ":/app:ro", "-v", bin + ":" + path.Dir(out)}
	if owner == "" {
		args = append(args, "--", img.Builder)
	} else {
		args = append(args, "-e", "CAIRO_OWNER="+owner, "--entrypoint", "/bin/sh", "--", img.Builder,
			"-c", `set -e; /src/scripts/cairo-build "$@"; chown "$CAIRO_OWNER" `+out, "cairo-build")
	}
	return append(append(args, img.Build...), "-o", out)
}

// buildImage builds the native image with the app's extensions, and says
// which extensions of the release's binary the image does not have.
func (c *cli) buildImage(ctx context.Context, p *project, l *lock.Lock, img scaffold.Image) (string, error) {
	inputs := inputsOf(l, p.file.Build)
	tag := "cairo-app-" + strings.TrimPrefix(dockerrun.Container(p.dir), "cairo-") + ":" + inputs[:12]
	fmt.Fprintf(c.errw, "Building the app's image %s from %s\n", tag, img.Base)
	// No context: the Dockerfile copies nothing of the app.
	if err := c.docker(ctx, bytes.NewReader(scaffold.DevDockerfile(img)), "build", "-t", tag, "-"); err != nil {
		return "", err
	}
	fmt.Fprintf(c.out, "Built %s: cairo serve runs the app in it\n", tag)
	before, err1 := imageModules(ctx, l.Image)
	after, err2 := imageModules(ctx, tag)
	if err1 == nil && err2 == nil {
		if lost := missing(before, after); len(lost) > 0 {
			fmt.Fprintf(c.out, "The image lacks extensions that Cairo's binary has: %s (cairo ext add them when the app uses them)\n", strings.Join(lost, ", "))
		}
	}
	return tag, nil
}

func (c *cli) docker(ctx context.Context, stdin *bytes.Reader, args ...string) error {
	cmd := exec.CommandContext(ctx, "docker", args...)
	if stdin != nil {
		cmd.Stdin = stdin
	}
	cmd.Stdout, cmd.Stderr = c.errw, c.errw
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("docker %s: %w", args[0], err)
	}
	return nil
}

func imageModules(ctx context.Context, image string) ([]string, error) {
	out, err := exec.CommandContext(ctx, "docker", "run", "--rm", "--", image, "php", "-m").Output()
	if err != nil {
		return nil, err
	}
	return modules(out), nil
}

// modules are the extensions php -m lists, by their lower-case names.
func modules(out []byte) []string {
	var names []string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.ToLower(strings.TrimSpace(line))
		if line == "" || strings.HasPrefix(line, "[") {
			continue
		}
		if line == "zend opcache" {
			line = "opcache"
		}
		if !slices.Contains(names, line) {
			names = append(names, line)
		}
	}
	slices.Sort(names)
	return names
}

func missing(from, in []string) []string {
	var out []string
	for _, m := range from {
		if !slices.Contains(in, m) {
			out = append(out, m)
		}
	}
	return out
}
