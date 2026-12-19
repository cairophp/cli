package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/cairophp/cli/internal/lock"
)

// extList lists the extensions of cairo.yml with their pins, and those of
// the app's runtime.
func (c *cli) extList(ctx context.Context, p *project) error {
	l, err := lock.Read(p.lockPath())
	if err != nil {
		return err
	}
	wants := wantsOf(p.file.Build)
	if len(wants) == 0 {
		fmt.Fprintln(c.out, "cairo.yml's build: has no extension")
	}
	for _, w := range wants {
		i := -1
		if l != nil {
			i = slices.IndexFunc(l.Extensions, w.matches)
		}
		if i < 0 {
			fmt.Fprintf(c.out, "%s: not pinned (cairo ext update %s pins it)\n", w, w)
			continue
		}
		fmt.Fprintln(c.out, describe(l.Extensions[i]))
	}
	has, err := c.runtimeModules(ctx, p)
	if err != nil {
		return err
	}
	fmt.Fprintf(c.out, "The app's runtime has: %s\n", strings.Join(has, ", "))
	return nil
}

// extCheck says which extensions composer.json requires (ext-redis) and
// the app's runtime lacks, with the command that adds each, and fails when
// there is one.
func (c *cli) extCheck(ctx context.Context, p *project) error {
	required, err := composerExtensions(p.dir)
	if err != nil {
		return err
	}
	has, err := c.runtimeModules(ctx, p)
	if err != nil {
		return err
	}
	l, err := lock.Read(p.lockPath())
	if err != nil {
		return err
	}
	wants := wantsOf(p.file.Build)
	lacking := 0
	for _, name := range required {
		if slices.Contains(has, name) {
			continue
		}
		lacking++
		switch {
		case l != nil && slices.ContainsFunc(wants, func(w want) bool { return w.named(name, l.Extensions) }):
			fmt.Fprintf(c.out, "%s: in cairo.yml, not built yet: cairo build\n", name)
		case slices.Contains(phpExtensions, name):
			fmt.Fprintf(c.out, "%s: cairo ext add %s\n", name, name)
		default:
			fmt.Fprintf(c.out, "%s: cairo ext add --pecl %s, or the package of Packagist that has it: cairo ext add --pie VENDOR/PACKAGE\n", name, name)
		}
	}
	if lacking > 0 {
		return exitError(1)
	}
	fmt.Fprintf(c.out, "The app's runtime has every extension composer.json requires (%d)\n", len(required))
	return nil
}

// composerExtensions are the extensions composer.json requires, by their
// module names (ext-zend-opcache: opcache), sorted.
func composerExtensions(dir string) ([]string, error) {
	data, err := os.ReadFile(filepath.Join(dir, "composer.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errors.New("ext check: the app has no composer.json")
	}
	if err != nil {
		return nil, err
	}
	var composer struct {
		Require map[string]string `json:"require"`
	}
	if err := json.Unmarshal(data, &composer); err != nil {
		return nil, fmt.Errorf("composer.json: %w", err)
	}
	var out []string
	for pkg := range composer.Require {
		name, ok := strings.CutPrefix(strings.ToLower(pkg), "ext-")
		if !ok {
			continue
		}
		if name == "zend-opcache" {
			name = "opcache"
		}
		out = append(out, name)
	}
	sort.Strings(out)
	return out, nil
}

// runtimeModules are the extensions of the runtime the app runs on now:
// its own, or the release's where its own is not built.
func (c *cli) runtimeModules(ctx context.Context, p *project) ([]string, error) {
	r, err := c.runnerFor(ctx, p)
	if errors.Is(err, errNotBuilt) {
		var l *lock.Lock
		if l, err = c.locked(ctx, p); err == nil {
			r, err = c.releaseRunner(ctx, p, l)
		}
	}
	if err != nil {
		return nil, err
	}
	out, err := r.output(ctx, "php", "-m")
	if err != nil {
		return nil, err
	}
	return modules(out), nil
}
