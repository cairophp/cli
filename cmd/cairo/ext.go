package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"slices"
	"strings"

	"github.com/cairophp/cairo/config"
	"github.com/cairophp/cairo/phpext"

	"github.com/cairophp/cli/internal/extpin"
	"github.com/cairophp/cli/internal/lock"
	"github.com/cairophp/cli/internal/yamledit"
)

// phpExtensions are PHP's own extensions that a build takes from PHP's
// source (the builder's, or the Debian image's docker-php-ext-install).
var phpExtensions = []string{
	"bcmath", "bz2", "calendar", "ctype", "curl", "dba", "exif", "ffi", "fileinfo", "filter", "ftp",
	"gd", "gettext", "gmp", "iconv", "intl", "ldap", "mbstring", "mysqli", "opcache", "pcntl",
	"pdo", "pdo_mysql", "pdo_pgsql", "pdo_sqlite", "pgsql", "phar", "posix", "readline", "session",
	"shmop", "simplexml", "snmp", "soap", "sockets", "sodium", "sysvmsg", "sysvsem", "sysvshm",
	"tidy", "xml", "xmlreader", "xmlwriter", "xsl", "zip",
}

const extUsage = "ext: cairo ext add NAME... | add --pecl NAME... | add --pie VENDOR/PACKAGE | add --folder PATH, " +
	"ext update [NAME...], ext remove NAME..., ext list, or ext check"

// extCommand adds PHP extensions to cairo.yml's build: and pins them in
// cairo.lock, pins them again, takes them out, lists them, or checks
// composer.json's against the app's runtime.
func extCommand(ctx context.Context, c *cli, args []string) error {
	if len(args) == 0 {
		return errors.New(extUsage)
	}
	p, err := findProject()
	if err != nil {
		return err
	}
	switch args[0] {
	case "add":
		return c.extAdd(ctx, p, args[1:])
	case "update":
		return c.extUpdate(ctx, p, args[1:])
	case "remove":
		return c.extRemove(p, args[1:])
	case "list":
		return c.extList(ctx, p)
	case "check":
		return c.extCheck(ctx, p)
	}
	return fmt.Errorf("ext: no command %q (add, update, remove, list or check)", args[0])
}

// stringList is a flag that may be given more than once.
type stringList []string

func (s *stringList) String() string     { return strings.Join(*s, " ") }
func (s *stringList) Set(v string) error { *s = append(*s, v); return nil }

func (c *cli) extAdd(ctx context.Context, p *project, args []string) error {
	fs := flag.NewFlagSet("ext add", flag.ContinueOnError)
	pecl := fs.Bool("pecl", false, "PECL packages, as name or name-version (apcu, redis-6.1.0)")
	pie := fs.String("pie", "", "a Packagist package of the type php-ext, as PIE installs one (phpredis/phpredis)")
	folder := fs.String("folder", "", "an extension in a folder of the app's (ext/billing)")
	version := fs.String("version", "", "with --pie: a Composer constraint (^6.3); the newest stable version by default")
	var options stringList
	fs.Var(&options, "option", "with --pie or --folder: an option of its configure (--enable-redis-zstd), once each")
	if err := fs.Parse(args); err != nil {
		return err
	}
	adds, err := addsOf(*pecl, *pie, *folder, *version, options, fs.Args())
	if err != nil {
		return err
	}
	l, err := c.locked(ctx, p)
	if err != nil {
		return err
	}
	pins, err := c.pinNew(ctx, p, l, adds)
	if err != nil || len(pins) == 0 {
		return err
	}
	if err := addToFile(p, adds, pins); err != nil {
		return err
	}
	if err := c.repin(ctx, p, l, pins); err != nil {
		return err
	}
	fmt.Fprintln(c.out, "Run cairo build to build them in")
	return nil
}

// addsOf are what ext add names: PHP's own extensions, PECL packages, one
// PIE package or one folder, checked as cairo.yml checks them.
func addsOf(pecl bool, pie, folder, version string, options, names []string) ([]want, error) {
	kinds := 0
	for _, set := range []bool{pecl, pie != "", folder != ""} {
		if set {
			kinds++
		}
	}
	switch {
	case kinds > 1:
		return nil, errors.New("ext add: one of --pecl, --pie and --folder at a time")
	case (version != "" && pie == "") || (len(options) > 0 && pie == "" && folder == ""):
		return nil, errors.New("ext add: --version goes with --pie, and --option with --pie or --folder")
	case (pie != "" || folder != "") && len(names) > 0:
		return nil, fmt.Errorf("ext add: --pie and --folder take one package or folder each, not %q too", names[0])
	case pie != "":
		if _, err := phpext.ParseConstraint(version); version != "" && err != nil {
			return nil, fmt.Errorf("ext add: --version %w", err)
		}
		return []want{{kind: phpext.PIE, pkg: pie, version: version, options: options}},
			errors.Join(phpext.CheckPackage(pie), phpext.CheckOptions(options))
	case folder != "":
		return []want{{kind: phpext.Path, path: folder, options: options}}, errors.Join(phpext.CheckPath(folder), phpext.CheckOptions(options))
	case len(names) == 0:
		return nil, errors.New("ext add: name the extensions")
	}
	var out []want
	for _, name := range names {
		if pecl {
			if err := phpext.CheckPECL(name); err != nil {
				return nil, fmt.Errorf("ext add: %w", err)
			}
			out = append(out, want{kind: phpext.PECL, name: name})
			continue
		}
		if !slices.Contains(phpExtensions, strings.ToLower(name)) {
			return nil, fmt.Errorf("ext add: %s is not one of PHP's own extensions; a PECL package is cairo ext add --pecl %s, a PIE package cairo ext add --pie VENDOR/PACKAGE", name, name)
		}
		out = append(out, want{kind: phpext.PHP, name: strings.ToLower(name)})
	}
	return out, nil
}

// pinNew pins each of adds that cairo.yml and the app's runtime lack, and
// says what it pinned; adds keeps those alone, in the order of the pins.
func (c *cli) pinNew(ctx context.Context, p *project, l *lock.Lock, adds []want) ([]phpext.Extension, error) {
	has, err := c.runtimeModules(ctx, p)
	if err != nil {
		fmt.Fprintln(c.errw, "cairo: could not ask the app's runtime for its extensions:", err)
	}
	r, err := extpin.New(l.PHP, p.dir)
	if err != nil {
		return nil, err
	}
	current := wantsOf(p.file.Build)
	pinned, _ := pinsFor(current, l.Extensions)
	var pins []phpext.Extension
	for _, w := range adds {
		if slices.ContainsFunc(current, func(o want) bool { return o.kind == w.kind && strings.EqualFold(o.source(), w.source()) }) {
			fmt.Fprintf(c.out, "%s: in cairo.yml already\n", w)
			continue
		}
		base, _, _ := strings.Cut(w.name, "-")
		if w.name != "" && slices.Contains(has, strings.ToLower(base)) {
			fmt.Fprintf(c.out, "%s: the app's runtime has it already\n", base)
			continue
		}
		e, err := pin(ctx, r, w)
		if err != nil {
			return nil, err
		}
		if slices.Contains(has, e.Name) {
			fmt.Fprintf(c.out, "%s (%s): the app's runtime has it already\n", e.Name, w)
			continue
		}
		taken := func(o phpext.Extension) bool { return strings.EqualFold(o.Name, e.Name) }
		if slices.ContainsFunc(pinned, taken) || slices.ContainsFunc(pins, taken) {
			return nil, fmt.Errorf("ext add: cairo.lock has an extension named %s already", e.Name)
		}
		fmt.Fprintln(c.out, "Pinned", describe(e))
		pins = append(pins, e)
	}
	return pins, nil
}

// source is what names a want's source whatever its version: a module, a
// PECL package, a PIE package, a folder.
func (w want) source() string {
	name, _, _ := strings.Cut(w.name, "-")
	return map[phpext.Kind]string{phpext.PHP: name, phpext.PECL: name, phpext.PIE: w.pkg, phpext.Path: w.path}[w.kind]
}

// pieItem and folderItem are entries of build.pie and build.folders as
// cairo.yml writes them.
type pieItem struct {
	Package string   `yaml:"package"`
	Version string   `yaml:"version,omitempty"`
	Options []string `yaml:"options,omitempty,flow"`
}

type folderItem struct {
	Path    string   `yaml:"path"`
	Options []string `yaml:"options,omitempty,flow"`
}

// addToFile writes to cairo.yml the wants that were pinned.
func addToFile(p *project, adds []want, pins []phpext.Extension) error {
	f, err := yamledit.Open(p.yml())
	if err != nil {
		return err
	}
	for _, w := range adds {
		if !slices.ContainsFunc(pins, w.sameSource) {
			continue
		}
		switch w.kind {
		case phpext.PHP:
			err = f.SetList("build", "extensions", append(f.List("build", "extensions"), w.name))
		case phpext.PECL:
			err = f.SetList("build", "pecl", append(f.List("build", "pecl"), w.name))
		case phpext.PIE:
			err = f.Append("build", "pie", pieItem{Package: w.pkg, Version: w.version, Options: w.options})
		case phpext.Path:
			err = f.Append("build", "folders", folderItem{Path: w.path, Options: w.options})
		}
		if err != nil {
			return err
		}
	}
	return f.Save()
}

// repin reads cairo.yml again and writes cairo.lock with fresh among its
// pins, in the order the file builds them, and reports the known
// vulnerabilities of the PIE packages.
func (c *cli) repin(ctx context.Context, p *project, l *lock.Lock, fresh []phpext.Extension) error {
	f, err := config.Load(p.yml())
	if err != nil {
		return err
	}
	p.file = f
	pins := slices.Clone(fresh)
	for _, e := range l.Extensions {
		if !slices.ContainsFunc(fresh, func(n phpext.Extension) bool { return strings.EqualFold(n.Name, e.Name) }) {
			pins = append(pins, e)
		}
	}
	kept, missing := pinsFor(wantsOf(f.Build), pins)
	for _, w := range missing {
		fmt.Fprintf(c.errw, "%s (%s) has no pin: cairo ext update %s pins it\n", w.at, w, w)
	}
	l.Extensions = kept
	if err := l.Write(p.lockPath()); err != nil {
		return err
	}
	c.advise(ctx, l)
	return nil
}

// advise reports Packagist's advisories of the pinned PIE packages, and
// those whose versions it cannot read as ones that may apply: a build
// reports both as well, and cairo build --strict refuses them.
func (c *cli) advise(ctx context.Context, l *lock.Lock) {
	found, err := extpin.Advisories(ctx, l.Extensions)
	if err != nil {
		fmt.Fprintln(c.errw, "cairo: Packagist's security advisories could not be read:", err)
	}
	for _, a := range found {
		if a.Unread {
			fmt.Fprintf(c.out, "Advisory %s of %s names its versions as %q, which cannot be read here: it may apply to the pinned version. %s %s\n",
				a.ID, a.Package, a.Affected, a.Title, a.Link)
			continue
		}
		fmt.Fprintf(c.out, "Known vulnerability of %s: %s (%s, versions %s) %s\n", a.Package, a.Title, a.ID, a.Affected, a.Link)
	}
}
