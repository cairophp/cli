package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/cairophp/cli/internal/yamledit"
)

// phpExtensions are PHP's own extensions that the official image builds
// (docker-php-ext-install); any other comes from PECL.
var phpExtensions = []string{
	"bcmath", "bz2", "calendar", "ctype", "curl", "dba", "exif", "ffi", "fileinfo", "filter", "ftp",
	"gd", "gettext", "gmp", "iconv", "intl", "ldap", "mbstring", "mysqli", "opcache", "pcntl",
	"pdo", "pdo_mysql", "pdo_pgsql", "pdo_sqlite", "pgsql", "phar", "posix", "readline", "session",
	"shmop", "simplexml", "snmp", "soap", "sockets", "sodium", "sysvmsg", "sysvsem", "sysvshm",
	"tidy", "xml", "xmlreader", "xmlwriter", "xsl", "zip",
}

// extName is what cairo.yml takes as an extension or a PECL package.
var extName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.\-]{0,63}$`)

// extCommand adds PHP extensions to cairo.yml's build:, takes them out,
// or lists them with those the app's runtime has.
func extCommand(ctx context.Context, c *cli, args []string) error {
	if len(args) == 0 {
		return errors.New("ext: cairo ext add [--pecl] NAME..., ext remove NAME..., or ext list")
	}
	p, err := findProject()
	if err != nil {
		return err
	}
	switch args[0] {
	case "add":
		return c.extAdd(ctx, p, args[1:])
	case "remove":
		return c.extRemove(p, args[1:])
	case "list":
		return c.extList(ctx, p)
	}
	return fmt.Errorf("ext: no command %q (add, remove or list)", args[0])
}

func (c *cli) extAdd(ctx context.Context, p *project, args []string) error {
	fs := flag.NewFlagSet("ext add", flag.ContinueOnError)
	pecl := fs.Bool("pecl", false, "PECL packages, as name or name-version (redis, redis-6.1.0)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return errors.New("ext add: name the extensions")
	}
	if len(p.file.Build.Go) > 0 || p.file.Build.Rust != "" {
		return errBothKinds
	}
	if err := checkExtNames(fs.Args(), *pecl); err != nil {
		return err
	}
	has, err := c.runtimeModules(ctx, p)
	if err != nil {
		fmt.Fprintln(c.errw, "cairo: could not ask the app's runtime for its extensions:", err)
	}
	key := map[bool]string{false: "extensions", true: "pecl"}[*pecl]
	f, err := yamledit.Open(p.yml())
	if err != nil {
		return err
	}
	list := f.List("build", key)
	var added []string
	for _, name := range fs.Args() {
		base, _, _ := strings.Cut(name, "-")
		switch {
		case slices.Contains(has, strings.ToLower(base)):
			fmt.Fprintf(c.out, "%s: the app's runtime has it already\n", base)
		case slices.ContainsFunc(list, func(v string) bool { b, _, _ := strings.Cut(v, "-"); return b == base }):
			fmt.Fprintf(c.out, "%s: in cairo.yml already\n", base)
		default:
			list = append(list, name)
			added = append(added, name)
		}
	}
	if len(added) == 0 {
		return nil
	}
	if err := f.SetList("build", key, list); err != nil {
		return err
	}
	if err := f.Save(); err != nil {
		return err
	}
	fmt.Fprintf(c.out, "Added %s to cairo.yml (build.%s): run cairo build\n", strings.Join(added, ", "), key)
	return nil
}

func checkExtNames(names []string, pecl bool) error {
	for _, name := range names {
		if !extName.MatchString(name) {
			return fmt.Errorf("ext add: %q is not an extension's name", name)
		}
		if !pecl && !slices.Contains(phpExtensions, strings.ToLower(name)) {
			return fmt.Errorf("ext add: %s is not one of PHP's own extensions; a PECL package is cairo ext add --pecl %s", name, name)
		}
	}
	return nil
}

func (c *cli) extRemove(p *project, names []string) error {
	if len(names) == 0 {
		return errors.New("ext remove: name the extensions")
	}
	f, err := yamledit.Open(p.yml())
	if err != nil {
		return err
	}
	var removed []string
	for _, key := range []string{"extensions", "pecl"} {
		list := f.List("build", key)
		kept := slices.DeleteFunc(slices.Clone(list), func(v string) bool {
			base, _, _ := strings.Cut(v, "-")
			if slices.Contains(names, v) || slices.Contains(names, base) {
				removed = append(removed, v)
				return true
			}
			return false
		})
		if len(kept) != len(list) {
			if err := f.SetList("build", key, kept); err != nil {
				return err
			}
		}
	}
	if len(removed) == 0 {
		return fmt.Errorf("ext remove: cairo.yml's build: has none of %s", strings.Join(names, ", "))
	}
	if err := f.Save(); err != nil {
		return err
	}
	fmt.Fprintf(c.out, "Removed %s from cairo.yml: run cairo build\n", strings.Join(removed, ", "))
	return nil
}

func (c *cli) extList(ctx context.Context, p *project) error {
	b := p.file.Build
	fmt.Fprintf(c.out, "cairo.yml build.extensions: %s\n", orNone(b.Extensions))
	fmt.Fprintf(c.out, "cairo.yml build.pecl:       %s\n", orNone(b.PECL))
	has, err := c.runtimeModules(ctx, p)
	if err != nil {
		return err
	}
	fmt.Fprintf(c.out, "The app's runtime has:      %s\n", strings.Join(has, ", "))
	return nil
}

// runtimeModules are the extensions of the runtime the app runs on now.
func (c *cli) runtimeModules(ctx context.Context, p *project) ([]string, error) {
	r, err := c.runnerFor(ctx, p)
	if err != nil {
		return nil, err
	}
	out, err := r.output(ctx, "php", "-m")
	if err != nil {
		return nil, err
	}
	return modules(out), nil
}

func orNone(list []string) string {
	if len(list) == 0 {
		return "none"
	}
	return strings.Join(list, ", ")
}
