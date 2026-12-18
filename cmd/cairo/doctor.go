package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/cairophp/cli/internal/lock"
	"github.com/cairophp/cli/internal/release"
	"github.com/cairophp/cli/internal/store"
)

// doctorCommand says what the app runs on and what is missing, one line a
// thing. Nothing it finds is an error: it only reads.
func doctorCommand(ctx context.Context, c *cli, args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("doctor takes no argument: %q", args[0])
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	line := func(what, format string, a ...any) { fmt.Fprintf(c.out, "%-10s %s\n", what, fmt.Sprintf(format, a...)) }
	line("CLI", "%s (%s/%s)%s", bare(version), runtime.GOOS, runtime.GOARCH, c.newer(ctx, release.CLI, version))
	line("Runs", "%s", map[bool]string{true: "on this machine", false: "in Docker"}[store.Native()])
	line("Docker", "%s", found("docker"))
	line("Composer", "%s", found("composer"))
	p, err := findProject()
	if err != nil {
		line("App", "%v", err)
		return nil
	}
	line("App", "%s", p.yml())
	l, err := lock.Read(p.lockPath())
	switch {
	case err != nil:
		line("Lock", "%v", err)
	case l == nil:
		line("Lock", "none: cairo install writes it")
	default:
		c.doctorLock(ctx, p, l, line)
	}
	if p.file.PHPIni == "" {
		line("php.ini", "none: PHP runs with Cairo's defaults")
	} else {
		line("php.ini", "%s", relTo(p.dir, p.file.PHPIni))
	}
	if dirs, _ := publishedSkills(p.dir); len(dirs) > 0 {
		line("Skills", "%s", strings.Join(relAll(p.dir, dirs), ", "))
	} else {
		line("Skills", "none: cairo skills publish")
	}
	s, err := serverOf(p)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		line("Server", "not running")
	case err != nil:
		line("Server", "%v", err)
	default:
		if info, err := s.Info(ctx); err == nil {
			line("Server", "running: Cairo %s, pid %d", bare(info.Version), info.PID)
		} else {
			line("Server", "not running")
		}
	}
	return nil
}

func (c *cli) doctorLock(ctx context.Context, p *project, l *lock.Lock, line func(string, string, ...any)) {
	follows := ""
	if !l.Follows(p.file.Cairo, p.file.PHP) {
		follows = " (cairo.yml asks for another: cairo install)"
	}
	line("Cairo", "%s on PHP %s%s%s", bare(l.Cairo), l.PHP, follows, c.newer(ctx, release.Runtime, l.Cairo))
	switch b, _ := p.readBuilt(); {
	case needsBuild(p.file.Build) && (b == nil || b.Inputs != inputsOf(l, p.file.Build)):
		line("Runtime", "the app's own, not built for this cairo.yml: cairo build")
	case needsBuild(p.file.Build) && b.Kind == kindImage:
		line("Runtime", "the app's image %s", b.Image)
	case needsBuild(p.file.Build):
		line("Runtime", "the app's own, %s", relTo(p.dir, p.statePath(builtBin)))
	case !store.Native():
		line("Runtime", "the image %s", l.Image)
	default:
		home, err := store.Home()
		if err != nil {
			line("Runtime", "%v", err)
			return
		}
		path := store.Path(home, l.Cairo, l.PHP)
		if err := store.Check(path, l); err != nil {
			line("Runtime", "not installed or not the lock's: cairo install (%v)", err)
		} else {
			line("Runtime", "%s (SHA-256 as the lock says)", path)
		}
	}
}

// newer is a note on the newest release of repo when it is newer than tag,
// and nothing when it is not or GitHub cannot be asked.
func (c *cli) newer(ctx context.Context, repo, tag string) string {
	rs, err := c.gh.Releases(ctx, repo)
	if err != nil {
		return ""
	}
	newest, err := release.Resolve(rs, "")
	if err != nil || tag == "dev" || !release.Newer(newest, "v"+bare(tag)) {
		return ""
	}
	return fmt.Sprintf("; %s is out", bare(newest))
}

func found(name string) string {
	path, err := exec.LookPath(name)
	if err != nil {
		return "not found"
	}
	return path
}

func relAll(dir string, paths []string) []string {
	out := make([]string, len(paths))
	for i, p := range paths {
		out[i] = filepath.ToSlash(relTo(dir, p))
	}
	return out
}
