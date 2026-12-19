package main

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/cairophp/cairo/config"
	"github.com/cairophp/cairo/phpext"

	"github.com/cairophp/cli/internal/extpin"
	"github.com/cairophp/cli/internal/lock"
)

// want is an extension that cairo.yml's build: asks for, as it says it.
type want struct {
	kind    phpext.Kind
	i       int      // its place in its list
	at      string   // where in cairo.yml: build.pie[0]
	name    string   // PHP's own: the module; PECL: name or name-version
	pkg     string   // PIE: vendor/package
	version string   // PIE: the constraint, "" for any
	path    string   // a folder of the app's
	options []string // PIE and folders
}

// wantsOf are the extensions of build:, in the order they are built:
// PHP's own, PECL's, PIE's and the app's folders, each in the file's order
// (the headers of one are there for the next).
func wantsOf(b config.Build) []want {
	var out []want
	for i, n := range b.Extensions {
		out = append(out, want{kind: phpext.PHP, i: i, at: fmt.Sprintf("build.extensions[%d]", i), name: n})
	}
	for i, n := range b.PECL {
		out = append(out, want{kind: phpext.PECL, i: i, at: fmt.Sprintf("build.pecl[%d]", i), name: n})
	}
	for i, p := range b.PIE {
		out = append(out, want{kind: phpext.PIE, i: i, at: fmt.Sprintf("build.pie[%d]", i), pkg: p.Package, version: p.Version, options: p.Options})
	}
	for i, d := range b.Folders {
		out = append(out, want{kind: phpext.Path, i: i, at: fmt.Sprintf("build.folders[%d]", i), path: d.Path, options: d.Options})
	}
	return out
}

// String is the want as a command names it: soap, apcu, phpredis/phpredis,
// ext/billing.
func (w want) String() string {
	switch w.kind {
	case phpext.PIE:
		return w.pkg
	case phpext.Path:
		return w.path
	}
	return w.name
}

// matches says whether the pin e is what w asks for: the same source, a
// version that the file allows, the same options.
func (w want) matches(e phpext.Extension) bool {
	if e.Kind() != w.kind {
		return false
	}
	switch w.kind {
	case phpext.PHP:
		return strings.EqualFold(e.Name, w.name)
	case phpext.PECL:
		name, version, _ := strings.Cut(w.name, "-")
		pinned, pinnedVersion, _ := strings.Cut(e.PECL, "-")
		return strings.EqualFold(name, pinned) && (version == "" || version == pinnedVersion)
	case phpext.PIE:
		return e.PIE == w.pkg && allows(w.version, e.Version) && slices.Equal(e.Options, w.options)
	}
	return e.Path == w.path && slices.Equal(e.Options, w.options)
}

// sameSource says whether e pins the same source as w asks for, whatever
// its version and options: the pin that cairo ext update replaces.
func (w want) sameSource(e phpext.Extension) bool {
	if e.Kind() != w.kind {
		return false
	}
	switch w.kind {
	case phpext.PHP:
		return strings.EqualFold(e.Name, w.name)
	case phpext.PECL:
		name, _, _ := strings.Cut(w.name, "-")
		pinned, _, _ := strings.Cut(e.PECL, "-")
		return strings.EqualFold(name, pinned)
	case phpext.PIE:
		return e.PIE == w.pkg
	}
	return e.Path == w.path
}

// allows says whether the constraint of cairo.yml takes version.
func allows(constraint, version string) bool {
	if constraint == "" {
		return true
	}
	c, err1 := phpext.ParseConstraint(constraint)
	v, err2 := phpext.ParseVersion(version)
	return err1 == nil && err2 == nil && c.Allows(v)
}

// pinsFor are the pins among pins of what wants asks for, in its order,
// and the wants that have none.
func pinsFor(wants []want, pins []phpext.Extension) (kept []phpext.Extension, missing []want) {
	for _, w := range wants {
		i := slices.IndexFunc(pins, w.matches)
		if i < 0 {
			missing = append(missing, w)
			continue
		}
		kept = append(kept, pins[i])
	}
	return kept, missing
}

// pinned brings cairo.lock's pins to cairo.yml's build: as it is: a pin
// that the file no longer asks for is dropped, the rest are put in its
// order. A want with no pin is an error: a build reads the lock alone, and
// a name is pinned by cairo ext add or cairo ext update, never by a build.
func (c *cli) pinned(p *project, l *lock.Lock) error {
	kept, missing := pinsFor(wantsOf(p.file.Build), l.Extensions)
	if len(missing) > 0 {
		names := make([]string, len(missing))
		for i, w := range missing {
			names[i] = w.String()
		}
		return fmt.Errorf("%s (%s) has no pin in cairo.lock, or not the one cairo.yml asks for: cairo ext update %s pins it",
			missing[0].at, missing[0], strings.Join(names, " "))
	}
	if slices.EqualFunc(kept, l.Extensions, sameExtension) {
		return nil
	}
	l.Extensions = kept
	if err := l.Write(p.lockPath()); err != nil {
		return err
	}
	fmt.Fprintln(c.errw, "cairo.lock: the pins follow cairo.yml's build: again")
	return nil
}

// keepPins carries the pins of the lock before into the lock of another
// release: a source is the same whatever Cairo builds it, and one pinned
// for another PHP is pinned again by cairo ext update.
func (c *cli) keepPins(before, after *lock.Lock) {
	if before == nil || len(before.Extensions) == 0 {
		return
	}
	after.Extensions = before.Extensions
	if before.PHP != after.PHP {
		fmt.Fprintf(c.errw, "cairo.lock's extensions were pinned for PHP %s: cairo ext update pins them for PHP %s\n", before.PHP, after.PHP)
	}
}

func sameExtension(a, b phpext.Extension) bool {
	return a.Name == b.Name && a.PECL == b.PECL && a.SHA256 == b.SHA256 && a.PIE == b.PIE && a.Version == b.Version &&
		a.Commit == b.Commit && a.URL == b.URL && a.Files == b.Files && a.Path == b.Path && slices.Equal(a.Options, b.Options)
}

// pin resolves w into what cairo.lock pins of it: for PECL and PIE, the
// newest release that cairo.yml allows, fetched once and checked.
func pin(ctx context.Context, r *extpin.Resolver, w want) (phpext.Extension, error) {
	switch w.kind {
	case phpext.PECL:
		return r.PECL(ctx, w.name)
	case phpext.PIE:
		return r.PIE(ctx, w.pkg, w.version, w.options)
	case phpext.Path:
		return r.Folder(w.path, w.options)
	}
	return extpin.Own(w.name)
}

// describe is a pin as the developer checks it: what it is, and where it
// comes from.
func describe(e phpext.Extension) string {
	switch e.Kind() {
	case phpext.PECL:
		return fmt.Sprintf("%s: PECL %s, archive sha256 %s", e.Name, e.PECL, e.SHA256)
	case phpext.PIE:
		repo := strings.TrimSuffix(e.URL, "/zipball/"+e.Commit)
		repo = strings.Replace(repo, "https://api.github.com/repos/", "https://github.com/", 1)
		return fmt.Sprintf("%s: %s %s, %s commit %s, files %s", e.Name, e.PIE, e.Version, repo, e.Commit, e.Files)
	case phpext.Path:
		return fmt.Sprintf("%s: the folder %s", e.Name, e.Path)
	}
	return e.Name + ": PHP's own"
}
