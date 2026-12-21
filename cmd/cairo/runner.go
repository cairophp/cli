package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/cairophp/cairo/config"
	"github.com/cairophp/cli/internal/dockerrun"
	"github.com/cairophp/cli/internal/lock"
	"github.com/cairophp/cli/internal/store"
	"golang.org/x/term"
)

// runner is how the app's runtime runs on this machine: a binary on Linux,
// or an image in Docker.
type runner struct {
	p      *project
	l      *lock.Lock
	binary string // the runtime on this machine, or one to mount in Docker
	image  string // "" where the binary runs on the machine
}

// runnerFor finds the app's runtime, downloading the release's when it is
// not there. An app whose cairo.yml asks for an own runtime runs only on
// what cairo build made from that same file.
func (c *cli) runnerFor(ctx context.Context, p *project) (*runner, error) {
	l, err := c.locked(ctx, p)
	if err != nil {
		return nil, err
	}
	r := &runner{p: p, l: l}
	b, err := p.readBuilt()
	if err != nil {
		return nil, err
	}
	if !needsBuild(p.file.Build) {
		return c.releaseRunner(ctx, p, l)
	}
	if ok, err := p.current(l, b); err != nil {
		return nil, err
	} else if !ok {
		return nil, errNotBuilt
	}
	if b.Kind == kindImage {
		r.image = b.Image
		return r, nil
	}
	r.binary = p.statePath(builtBin)
	if !store.Native() {
		r.image = l.Image
		return r, store.ImageOnce(ctx, c.attest, l.Cairo, l.Image)
	}
	return r, nil
}

var errNotBuilt = errors.New("cairo.yml's build: is not built, or it or a folder it names has changed since: run cairo build")

// releaseRunner is the release's runtime, downloaded where it is not there.
func (c *cli) releaseRunner(ctx context.Context, p *project, l *lock.Lock) (*runner, error) {
	r := &runner{p: p, l: l}
	if !store.Native() {
		r.image = l.Image
		return r, store.ImageOnce(ctx, c.attest, l.Cairo, l.Image)
	}
	var err error
	r.binary, err = store.Ensure(ctx, c.gh, c.attest, l, c.errw)
	return r, err
}

// run is the runtime's command line, as the process's own, or as a child
// when wait is set: the process becomes the runtime (or docker), so that
// a signal or a terminal reaches it as it would reach the runtime run by
// hand.
func (r *runner) run(args []string, wait bool, serve bool) error {
	if r.image == "" {
		return start(r.binary, append([]string{"cairo-runtime"}, args...), r.nativeEnv(), wait)
	}
	docker, err := exec.LookPath("docker")
	if err != nil {
		return errors.New("the runtime runs in Docker here, and docker was not found: install Docker Desktop, or Docker Engine")
	}
	return start(docker, append([]string{"docker"}, r.docker(args, serve).Command()...), os.Environ(), wait)
}

// foundEnv is the runtime's mark of a cairo.yml that was checked before it
// was named in CAIRO_CONFIG (foundEnv in cairophp/cairo's cmd/cairo): the
// runtime, and the PHP its scripts start, read that path again with the same
// owner checks. The CLI checked the file it found or was named (readOwn).
const foundEnv = "CAIRO_CONFIG_FOUND"

func (r *runner) nativeEnv() []string {
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return strings.HasPrefix(kv, "CAIRO_CONFIG=") || strings.HasPrefix(kv, foundEnv+"=")
	})
	env = append(env, "CAIRO_CONFIG="+r.p.yml(), foundEnv+"="+r.p.yml())
	if os.Getenv("CAIRO_BINARY") == "" {
		// What Laravel's cairo:serve and Octane's driver start.
		env = append(env, "CAIRO_BINARY="+r.binary)
	}
	return env
}

// docker is the docker run of the runtime with args: the app's directory
// mounted, the current directory under it, and for serve the container
// named after the app and the ports of cairo.yml published.
func (r *runner) docker(args []string, serve bool) dockerrun.Run {
	cwd, _ := os.Getwd()
	run := dockerrun.Run{
		Image:   r.image,
		Dir:     r.p.dir,
		Workdir: dockerrun.Workdir(r.p.dir, cwd),
		TTY:     terminal(os.Stdin) && terminal(os.Stdout),
		Binary:  r.binary,
		Env:     append([]string{"CAIRO_CONFIG=/app/" + config.Name}, r.envNames()...),
	}
	if runtime.GOOS == "linux" {
		run.User = strconv.Itoa(os.Getuid()) + ":" + strconv.Itoa(os.Getgid())
	}
	if !serve {
		run.Args = args
		return run
	}
	run.Name = dockerrun.Container(r.p.dir)
	served := dockerrun.Ports(r.p.file)
	for _, w := range served.Warnings {
		fmt.Fprintln(os.Stderr, "cairo:", w)
	}
	run.Publish = served.Publish
	run.Args = args
	if served.Listen != "" && !hasFlag(args, "listen") {
		run.Args = append([]string{args[0], "--listen", served.Listen}, args[1:]...)
	}
	return run
}

func (r *runner) envNames() []string {
	data, err := os.ReadFile(r.p.yml())
	if err != nil {
		return nil
	}
	return dockerrun.EnvNames(data)
}

// hasFlag says whether args give the flag name (-name, --name, --name=v).
func hasFlag(args []string, name string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if !strings.HasPrefix(a, "-") {
			continue
		}
		a = strings.TrimLeft(a, "-")
		if a == name || strings.HasPrefix(a, name+"=") {
			return true
		}
	}
	return false
}

// terminal says whether f is a terminal.
func terminal(f *os.File) bool { return term.IsTerminal(int(f.Fd())) }

// output is what the runtime prints for args, for a command of the CLI's
// own that reads it (php -m).
func (r *runner) output(ctx context.Context, args ...string) ([]byte, error) {
	var cmd *exec.Cmd
	if r.image == "" {
		cmd = exec.CommandContext(ctx, r.binary, args...)
		cmd.Env = r.nativeEnv()
	} else {
		run := r.docker(args, false)
		run.TTY = false
		cmd = exec.CommandContext(ctx, "docker", run.Command()...)
	}
	cmd.Stderr = os.Stderr
	return cmd.Output()
}
