package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/cairophp/cli/internal/lock"
	"github.com/cairophp/cli/internal/release"
	"github.com/cairophp/cli/internal/selfupdate"
	"github.com/cairophp/cli/internal/yamledit"
)

// upgradeCommand moves the app to a newer Cairo (cairo upgrade [VERSION]),
// or replaces the CLI with its newest release (cairo upgrade --cli).
func upgradeCommand(ctx context.Context, c *cli, args []string) error {
	fs := flag.NewFlagSet("upgrade", flag.ContinueOnError)
	self := fs.Bool("cli", false, "upgrade this command itself to its newest release, and nothing else")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *self {
		if fs.NArg() > 0 {
			return errors.New("upgrade --cli takes no version: it installs the newest release of the CLI")
		}
		return c.upgradeCLI(ctx)
	}
	if fs.NArg() > 1 {
		return fmt.Errorf("upgrade takes one version at most, got %d", fs.NArg())
	}
	p, err := findProject()
	if err != nil {
		return err
	}
	return c.upgradeApp(ctx, p, fs.Arg(0))
}

func (c *cli) upgradeCLI(ctx context.Context) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	tag, err := selfupdate.Upgrade(ctx, c.gh, c.attest, exe, version, c.errw)
	if err != nil {
		return fmt.Errorf("upgrade --cli: %w", err)
	}
	if tag == "" {
		fmt.Fprintf(c.out, "The cairo CLI is the newest release: %s\n", bare(version))
		return nil
	}
	fmt.Fprintf(c.out, "Upgraded the cairo CLI from %s to %s\n", bare(version), bare(tag))
	return nil
}

func (c *cli) upgradeApp(ctx context.Context, p *project, spec string) error {
	old, err := lock.Read(p.lockPath())
	if err != nil {
		return err
	}
	php := p.file.PHP
	if php == "" && old != nil {
		php = old.PHP // the PHP it runs on, where cairo.yml names none
	}
	l, err := c.resolve(ctx, spec, php)
	if err != nil {
		return err
	}
	if old != nil && (old.Cairo == l.Cairo || spec == "" && !release.Newer(l.Cairo, old.Cairo)) {
		fmt.Fprintf(c.out, "The app is on Cairo %s already\n", bare(old.Cairo))
		return nil
	}
	if err := pinVersion(p, spec, l); err != nil {
		return err
	}
	c.keepPins(old, l)
	if err := l.Write(p.lockPath()); err != nil {
		return err
	}
	fmt.Fprintf(c.out, "Cairo %s, PHP %s: cairo.yml and cairo.lock\n", bare(l.Cairo), l.PHP)
	if err := c.install(ctx, l); err != nil {
		return err
	}
	c.afterUpgrade(ctx, p, l)
	fmt.Fprintf(c.out, "What changed: https://github.com/%s/releases/tag/%s\n", release.Runtime, l.Cairo)
	return nil
}

// pinVersion writes the release to cairo.yml as precisely as the file or
// the command named it: "0.19" stays a minor version, "0.19.1" an exact one.
func pinVersion(p *project, spec string, l *lock.Lock) error {
	named := spec
	if named == "" {
		named = p.file.Cairo
	}
	pin := release.Minor(l.Cairo)
	if exactVersion(named) {
		pin = bare(l.Cairo)
	}
	f, err := yamledit.Open(p.yml())
	if err != nil {
		return err
	}
	if err := f.SetString("cairo", pin); err != nil {
		return err
	}
	return f.Save()
}

// exactVersion says whether a version names a release (0.18.1) rather
// than the newest of a minor version (0.18).
func exactVersion(v string) bool {
	return strings.Count(strings.TrimPrefix(v, "v"), ".") >= 2
}

// afterUpgrade brings what the app has of the release up to it: the
// skills it published, the stubs it requires, the runtime it built.
func (c *cli) afterUpgrade(ctx context.Context, p *project, l *lock.Lock) {
	if dirs, keep := publishedSkills(p.dir); len(dirs) > 0 {
		if err := c.publishSkills(ctx, p, l, keep, dirs); err != nil {
			fmt.Fprintln(c.errw, "cairo: the skills were not published again:", err)
		}
	}
	if requiresStubs(p.dir) {
		if err := c.requireStubs(ctx, p, l); err != nil {
			fmt.Fprintln(c.errw, "cairo: the stubs were not upgraded:", err)
		}
	}
	if needsBuild(p.file.Build) {
		fmt.Fprintln(c.out, "The app has its own runtime (cairo.yml's build:): run cairo build to build it on the new release")
	}
}
