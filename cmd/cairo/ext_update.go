package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/cairophp/cairo/phpext"

	"github.com/cairophp/cli/internal/extpin"
	"github.com/cairophp/cli/internal/lock"
	"github.com/cairophp/cli/internal/yamledit"
)

// extUpdate pins the extensions of cairo.yml that names choose (all of
// them where it names none) again: the newest release that the file
// allows, fetched and checked, and says what changed before it writes
// cairo.lock. It pins what the file has and the lock lacks as well.
func (c *cli) extUpdate(ctx context.Context, p *project, names []string) error {
	wants := wantsOf(p.file.Build)
	if len(wants) == 0 {
		return errors.New("ext update: cairo.yml's build: has no extension")
	}
	l, err := c.locked(ctx, p)
	if err != nil {
		return err
	}
	chosen, err := choose(wants, l.Extensions, names)
	if err != nil {
		return err
	}
	r, err := extpin.New(l.PHP, p.dir)
	if err != nil {
		return err
	}
	pins := slices.Clone(l.Extensions)
	for _, w := range chosen {
		e, err := pin(ctx, r, w)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(pins, w.sameSource)
		switch {
		case i < 0:
			fmt.Fprintln(c.out, "Pinned", describe(e))
			pins = append(pins, e)
		case sameExtension(pins[i], e):
			fmt.Fprintln(c.out, "Unchanged", describe(e))
		default:
			fmt.Fprintf(c.out, "Updated %s\n  was %s\n", describe(e), describe(pins[i]))
			pins[i] = e
		}
	}
	return c.repin(ctx, p, l, pins)
}

// choose are the wants that names name, by what cairo.yml names (soap,
// apcu, phpredis/phpredis, ext/billing) or by the module of their pin; all
// of them where names is empty.
func choose(wants []want, pins []phpext.Extension, names []string) ([]want, error) {
	if len(names) == 0 {
		return wants, nil
	}
	var out []want
	for _, name := range names {
		i := slices.IndexFunc(wants, func(w want) bool { return w.named(name, pins) })
		if i < 0 {
			return nil, fmt.Errorf("cairo.yml's build: has no extension %s", name)
		}
		out = append(out, wants[i])
	}
	return out, nil
}

// pinsOf returns the pins of l, and none for an app that has no cairo.lock
// yet (lock.Read's nil).
func pinsOf(l *lock.Lock) []phpext.Extension {
	if l == nil {
		return nil
	}
	return l.Extensions
}

// named says whether name names w: as cairo.yml does, or by its pinned
// module.
func (w want) named(name string, pins []phpext.Extension) bool {
	if strings.EqualFold(w.String(), name) || strings.EqualFold(w.source(), name) {
		return true
	}
	i := slices.IndexFunc(pins, w.sameSource)
	return i >= 0 && strings.EqualFold(pins[i].Name, name)
}

// extRemove takes extensions out of cairo.yml and their pins out of
// cairo.lock.
func (c *cli) extRemove(p *project, names []string) error {
	if len(names) == 0 {
		return errors.New("ext remove: name the extensions")
	}
	l, err := lock.Read(p.lockPath())
	if err != nil {
		return err
	}
	wants := wantsOf(p.file.Build)
	gone, err := choose(wants, pinsOf(l), names)
	if err != nil {
		return fmt.Errorf("ext remove: %w", err)
	}
	f, err := yamledit.Open(p.yml())
	if err != nil {
		return err
	}
	keys := map[phpext.Kind]string{phpext.PHP: "extensions", phpext.PECL: "pecl", phpext.PIE: "pie", phpext.Path: "folders"}
	for kind, key := range keys {
		err := f.Drop("build", key, func(i int) bool {
			return slices.ContainsFunc(gone, func(w want) bool { return w.kind == kind && w.i == i })
		})
		if err != nil {
			return err
		}
	}
	if err := f.Save(); err != nil {
		return err
	}
	removed := make([]string, len(gone))
	for i, w := range gone {
		removed[i] = w.String()
	}
	fmt.Fprintf(c.out, "Removed %s from cairo.yml\n", strings.Join(removed, ", "))
	if l == nil {
		return nil
	}
	l.Extensions = slices.DeleteFunc(l.Extensions, func(e phpext.Extension) bool {
		return slices.ContainsFunc(gone, func(w want) bool { return w.sameSource(e) })
	})
	return l.Write(p.lockPath())
}
