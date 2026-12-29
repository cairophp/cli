package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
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
	"github.com/cairophp/cli/internal/scaffold"
	"github.com/cairophp/cli/internal/store"
)

// buildCommand makes the app's own runtime from cairo.yml's build: and the
// pins of cairo.lock, in Docker: Cairo's static binary with the extensions
// and the app's native functions compiled in, or, with --debian, the
// release's Debian image with the extensions built in it.
func buildCommand(ctx context.Context, c *cli, args []string) error {
	flags := flag.NewFlagSet("build", flag.ContinueOnError)
	debian := flags.Bool("debian", false, "build the extensions into the release's Debian image, whose PHP loads them as .so files")
	strict := flags.Bool("strict", false, "stop on a known vulnerability of a Go module, a crate or a PIE package, or where none could be looked for")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("build takes no argument: %q", flags.Arg(0))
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
	if err := c.pinned(p, l); err != nil {
		return err
	}
	img, err := c.imageOf(ctx, p, l, imageOptions{debian: *debian, strict: *strict})
	if err != nil {
		return err
	}
	if _, err := exec.LookPath("docker"); err != nil {
		return errors.New("cairo build builds in Docker, and docker was not found")
	}
	// What the build starts from is the release's, checked as its runtime is.
	from := img.Base
	if img.Runtime != nil {
		from = img.Runtime.Builder
	}
	if err := store.ImageOnce(ctx, c.attest, l.Cairo, from); err != nil {
		return err
	}
	// What it is made of is read before the build is: a file that changes
	// meanwhile leaves a runtime that is not current, never the reverse.
	b := &built{Kind: kindBinary, Cairo: l.Cairo, PHP: l.PHP}
	if b.Inputs, err = p.inputsOf(l); err != nil {
		return err
	}
	if b.Looks, err = p.looksOf(l); err != nil {
		return err
	}
	switch {
	case img.Debian != nil:
		b.Kind = kindImage
		b.Image, err = c.buildImage(ctx, p, l, img, b.Inputs)
	case img.Runtime.Legacy:
		err = c.buildLegacy(ctx, p, img.Runtime)
	default:
		err = c.buildStatic(ctx, p, l, img)
	}
	if err != nil {
		return err
	}
	return p.writeBuilt(b)
}

// buildStatic has Docker build the app's runtime from a context of the
// files the build reads alone, and keeps the binary it outputs in .cairo.
func (c *cli) buildStatic(ctx context.Context, p *project, l *lock.Lock, img scaffold.Image) error {
	work, err := os.MkdirTemp("", "cairo-build-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	dockerfile, dir, err := buildContext(p, l, work, img.Runtime.Copy, scaffold.BuildDockerfile(img))
	if err != nil {
		return err
	}
	bin := p.statePath(builtBin)
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		return err
	}
	// Beside where the binary goes, so that it moves there whole.
	out, err := os.MkdirTemp(filepath.Dir(bin), ".build-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(out)
	fmt.Fprintf(c.errw, "Building the app's runtime with %s\n", img.Runtime.Builder)
	if err := c.docker(ctx, "build", "--file", dockerfile, "--output", outputFlag(out), "--", dir); err != nil {
		return err
	}
	made := filepath.Join(out, "cairo-runtime")
	if err := os.Chmod(made, 0o755); err != nil {
		return fmt.Errorf("the build output no runtime: %w", err)
	}
	if err := os.Rename(made, bin); err != nil {
		return err
	}
	fmt.Fprintf(c.out, "Built %s: the app runs on it from now on\n", relTo(p.dir, bin))
	return nil
}

// buildLegacy has a builder of an older release write the app's runtime
// into .cairo: it runs in one step, as root, on the app.
func (c *cli) buildLegacy(ctx context.Context, p *project, r *scaffold.Runtime) error {
	if err := os.MkdirAll(filepath.Dir(p.statePath(builtBin)), 0o755); err != nil {
		return err
	}
	owner := ""
	if runtime.GOOS == "linux" {
		owner = strconv.Itoa(os.Getuid()) + ":" + strconv.Itoa(os.Getgid())
	}
	fmt.Fprintf(c.errw, "Building the app's runtime with %s\n", r.Builder)
	if err := c.docker(ctx, builderRun(p.dir, filepath.Dir(p.statePath(builtBin)), r, owner)...); err != nil {
		return err
	}
	fmt.Fprintf(c.out, "Built %s: the app runs on it from now on\n", relTo(p.dir, p.statePath(builtBin)))
	return nil
}

// builderRun is the docker run of an older builder for the app in dir,
// whose binary is written into bin. The app is read-only in there and bin
// alone is written: the builder runs the build scripts of the app's crates
// and modules, as root, and they have no business in the app's files (its
// .git/hooks, its vendor/). owner (uid:gid, on Linux) is given the binary.
func builderRun(dir, bin string, r *scaffold.Runtime, owner string) []string {
	out := "/app/" + stateDir + "/" + builtBin
	args := []string{"run", "--rm", "-v", dir + ":/app:ro", "-v", bin + ":" + path.Dir(out)}
	if owner == "" {
		args = append(args, "--", r.Builder)
	} else {
		args = append(args, "-e", "CAIRO_OWNER="+owner, "--entrypoint", "/bin/sh", "--", r.Builder,
			"-c", `set -e; /src/scripts/cairo-build "$@"; chown "$CAIRO_OWNER" `+out, "cairo-build")
	}
	return append(append(args, r.Args...), "-o", out)
}

// buildImage builds the release's Debian image with the app's extensions,
// and says which extensions of the release's binary the image does not
// have.
func (c *cli) buildImage(ctx context.Context, p *project, l *lock.Lock, img scaffold.Image, inputs string) (string, error) {
	work, err := os.MkdirTemp("", "cairo-build-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	dockerfile, dir, err := buildContext(p, l, work, img.Debian.Copy, scaffold.DevDockerfile(img))
	if err != nil {
		return "", err
	}
	tag := "cairo-app-" + strings.TrimPrefix(dockerrun.Container(p.dir), "cairo-") + ":" + inputs[:12]
	fmt.Fprintf(c.errw, "Building the app's image %s from %s\n", tag, img.Base)
	if err := c.docker(ctx, "build", "--file", dockerfile, "--tag", tag, "--", dir); err != nil {
		return "", err
	}
	fmt.Fprintf(c.out, "Built %s: the app runs in it from now on\n", tag)
	checked, err := c.checkedImage(ctx, l)
	if err != nil {
		fmt.Fprintf(c.errw, "The image's extensions are not compared with those of Cairo's binary: %v\n", err)
		return tag, nil
	}
	before, err1 := imageModules(ctx, checked)
	after, err2 := imageModules(ctx, tag)
	if err1 == nil && err2 == nil {
		if lost := missing(before, after); len(lost) > 0 {
			fmt.Fprintf(c.out, "The image lacks extensions that Cairo's binary has: %s (cairo ext add them when the app uses them)\n", strings.Join(lost, ", "))
		}
	}
	return tag, nil
}

// checkedImage is the release's image of the lock, once it was checked as
// the runtime's image is before it runs: a release's from before
// attestations by the digest it was published with (the lock names it so
// once it is read), any other by its attestation.
func (c *cli) checkedImage(ctx context.Context, l *lock.Lock) (string, error) {
	return l.Image, store.ImageOnce(ctx, c.attest, l.Cairo, l.Image)
}

// docker runs docker with BuildKit, which the Dockerfiles of the CLI need
// (RUN --network, --output).
func (c *cli) docker(ctx context.Context, args ...string) error {
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Env = append(os.Environ(), "DOCKER_BUILDKIT=1")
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
	for _, line := range strings.Split(string(bytes.TrimSpace(out)), "\n") {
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
