package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/cairophp/cli/internal/lock"
	"github.com/cairophp/cli/internal/release"
	"github.com/cairophp/cli/internal/store"
	"github.com/cairophp/cli/internal/tarx"
)

// skillDirs are where coding agents read skills: .agents/skills (Codex,
// Copilot, Cursor, Gemini CLI and others) and .claude/skills (Claude Code).
var skillDirs = []string{".agents/skills", ".claude/skills"}

// maxSkills bounds the skills archive's download.
const maxSkills = 64 << 20

// skillsCommand writes the skills of the app's Cairo release, which tell
// coding agents how to build on it: cairo, and with a flag the framework's.
func skillsCommand(ctx context.Context, c *cli, args []string) error {
	if len(args) == 0 || args[0] != "publish" {
		return errors.New("skills: the command is cairo skills publish [--laravel] [--symfony] [--dir DIR]...")
	}
	fs := flag.NewFlagSet("skills publish", flag.ContinueOnError)
	laravel := fs.Bool("laravel", false, "add the skill for a Laravel app")
	symfony := fs.Bool("symfony", false, "add the skill for a Symfony app")
	var dirs multiFlag
	fs.Var(&dirs, "dir", "write into this skills directory instead of .agents/skills and .claude/skills (repeatable)")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("skills publish takes no argument: %q", fs.Arg(0))
	}
	p, err := findProject()
	if err != nil {
		return err
	}
	l, err := c.locked(ctx, p)
	if err != nil {
		return err
	}
	keep := []string{"cairo"}
	if *laravel {
		keep = append(keep, "cairo-laravel")
	}
	if *symfony {
		keep = append(keep, "cairo-symfony")
	}
	targets := make([]string, 0, len(skillDirs))
	for _, d := range dirs {
		abs, err := filepath.Abs(d)
		if err != nil {
			return err
		}
		targets = append(targets, abs)
	}
	if len(targets) == 0 {
		for _, d := range skillDirs {
			targets = append(targets, filepath.Join(p.dir, filepath.FromSlash(d)))
		}
	}
	return c.publishSkills(ctx, p, l, keep, targets)
}

// publishSkills unpacks the release's skills archive into dirs. A release
// from before the archive has the runtime publish them itself.
func (c *cli) publishSkills(ctx context.Context, p *project, l *lock.Lock, keep, dirs []string) error {
	if l.Skills == nil {
		return c.runtimeSkills(ctx, p, keep, dirs)
	}
	home, err := store.Home()
	if err != nil {
		return err
	}
	archive := filepath.Join(home, "skills", l.Cairo, l.Skills.Name)
	if exists(archive) {
		if err := store.CheckSum(archive, l.Skills.SHA256); err != nil {
			return err
		}
	} else {
		ctx, cancel := context.WithTimeout(ctx, release.Timeout)
		defer cancel()
		if err := c.gh.Fetch(ctx, release.Runtime, l.Cairo, l.Skills.Name, l.Skills.SHA256, archive, maxSkills); err != nil {
			return err
		}
		if err := c.attest.File(ctx, release.Runtime, l.Cairo, l.Skills.Name, archive); err != nil {
			os.Remove(archive)
			return err
		}
	}
	written, err := tarx.Skills(archive, keep, dirs)
	for _, w := range written {
		fmt.Fprintln(c.out, relTo(p.dir, w))
	}
	return err
}

func (c *cli) runtimeSkills(ctx context.Context, p *project, keep, dirs []string) error {
	r, err := c.runnerFor(ctx, p)
	if err != nil {
		return err
	}
	args := []string{"skills", "publish"}
	for _, k := range keep[1:] {
		args = append(args, "--"+strings.TrimPrefix(k, "cairo-"))
	}
	for _, d := range dirs {
		if r.image != "" {
			rel, err := filepath.Rel(p.dir, d)
			if err != nil || strings.HasPrefix(rel, "..") {
				return fmt.Errorf("%s is outside the app, which is all the runtime's container sees", d)
			}
			d = "/app/" + filepath.ToSlash(rel)
		}
		args = append(args, "--dir", d)
	}
	return r.run(args, true, false)
}

// publishedSkills are the skills directories of the app that have Cairo's
// skill, and the skills they have: what an upgrade publishes again.
func publishedSkills(dir string) (dirs, keep []string) {
	keep = []string{"cairo"}
	for _, d := range skillDirs {
		path := filepath.Join(dir, filepath.FromSlash(d))
		if !exists(filepath.Join(path, "cairo")) {
			continue
		}
		dirs = append(dirs, path)
		for _, framework := range []string{"cairo-laravel", "cairo-symfony"} {
			if exists(filepath.Join(path, framework)) && !slices.Contains(keep, framework) {
				keep = append(keep, framework)
			}
		}
	}
	return dirs, keep
}

// relTo is path as the developer knows it: inside dir, relative to it.
func relTo(dir, path string) string {
	if rel, err := filepath.Rel(dir, path); err == nil && !strings.HasPrefix(rel, "..") {
		return rel
	}
	return path
}

type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }
