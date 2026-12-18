package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os/exec"

	"github.com/cairophp/cli/internal/lock"
	"github.com/cairophp/cli/internal/release"
	"github.com/cairophp/cli/internal/store"
)

// installCommand installs the runtime that cairo.lock names, writing the
// lock from cairo.yml first where it is missing or out of date.
func installCommand(ctx context.Context, c *cli, args []string) error {
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	p, err := findProject()
	if err != nil {
		return err
	}
	l, err := c.locked(ctx, p)
	if err != nil {
		return err
	}
	if err := c.install(ctx, l); err != nil {
		return err
	}
	if needsBuild(p.file.Build) {
		if b, _ := p.readBuilt(); b == nil || b.Inputs != inputsOf(l, p.file.Build) {
			fmt.Fprintln(c.out, "cairo.yml's build: asks for the app's own runtime: run cairo build")
		}
	}
	return nil
}

// install puts the lock's runtime on this machine: its binary, or its
// image where the runtime runs in Docker.
func (c *cli) install(ctx context.Context, l *lock.Lock) error {
	if !store.Native() {
		if err := c.attest.Image(ctx, release.Runtime, l.Cairo, l.Image); err != nil {
			return err
		}
		return c.pull(ctx, l.Image)
	}
	path, err := store.Ensure(ctx, c.gh, c.attest, l, c.errw)
	if err != nil {
		return err
	}
	if err := store.Check(path, l); err != nil {
		return err
	}
	fmt.Fprintf(c.out, "Cairo %s for PHP %s: %s\n", bare(l.Cairo), l.PHP, path)
	return nil
}

func (c *cli) pull(ctx context.Context, image string) error {
	if _, err := exec.LookPath("docker"); err != nil {
		return errors.New("the runtime runs in Docker here, and docker was not found: install Docker Desktop, or Docker Engine")
	}
	cmd := exec.CommandContext(ctx, "docker", "pull", image)
	cmd.Stdout, cmd.Stderr = c.errw, c.errw
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("docker pull %s: %w", image, err)
	}
	fmt.Fprintf(c.out, "Cairo image %s\n", image)
	return nil
}
