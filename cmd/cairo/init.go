package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/cairophp/cairo/config"
	"github.com/cairophp/cli/internal/lock"
	"github.com/cairophp/cli/internal/release"
	"github.com/cairophp/cli/internal/scaffold"
)

type initOptions struct {
	framework  string // "", laravel or symfony
	octane     bool
	php, cairo string
	force      bool
	noComposer bool
}

// initCommand sets the app in the current directory up for Cairo: its
// cairo.yml and a production php.ini, a server.php for an app with no
// framework, cairo.lock and the runtime, and the package of its framework.
func initCommand(ctx context.Context, c *cli, args []string) error {
	o, err := parseInit(c, args)
	if err != nil {
		return err
	}
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	if err := checkInit(dir, o); err != nil {
		return err
	}
	l, err := c.resolve(ctx, o.cairo, o.php)
	if err != nil {
		return err
	}
	if err := writeInit(c, dir, o, l); err != nil {
		return err
	}
	if err := c.install(ctx, l); err != nil {
		fmt.Fprintln(c.errw, "cairo: the runtime is not installed yet:", err)
	}
	if err := c.setUpFramework(ctx, dir, o); err != nil {
		return err
	}
	nextSteps(c, o, l.Cairo)
	return nil
}

func parseInit(c *cli, args []string) (initOptions, error) {
	var o initOptions
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	laravel := fs.Bool("laravel", false, "a Laravel app: requires cairophp/laravel and publishes its server.php")
	symfony := fs.Bool("symfony", false, "a Symfony app: requires cairophp/symfony-runtime and names it in composer.json")
	fs.BoolVar(&o.octane, "octane", false, "a Laravel app served through Laravel Octane: requires laravel/octane and cairophp/laravel-octane too")
	fs.StringVar(&o.php, "php", "", "the PHP version (default: the newest of the release)")
	fs.StringVar(&o.cairo, "cairo", "", "the Cairo version, 0.19 or 0.19.1 (default: the newest)")
	fs.BoolVar(&o.force, "force", false, "write cairo.yml and php.ini again where they are")
	fs.BoolVar(&o.noComposer, "no-composer", false, "do not run Composer: print what to run instead")
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	if fs.NArg() > 0 {
		return o, fmt.Errorf("init takes no argument: %q (run it in the app's directory)", fs.Arg(0))
	}
	switch {
	case *laravel && *symfony:
		return o, errors.New("init: --laravel or --symfony, not both")
	case o.octane && *symfony:
		return o, errors.New("init: --octane is for a Laravel app")
	case *laravel || o.octane:
		o.framework = "laravel"
	case *symfony:
		o.framework = "symfony"
	case terminal(os.Stdin):
		f, err := askFramework(c)
		o.framework = f
		return o, err
	}
	return o, nil
}

// askFramework asks which framework the app is built on: the CLI never
// guesses it from the files.
func askFramework(c *cli) (string, error) {
	fmt.Fprint(c.out, "The app's framework: none, laravel or symfony [none]: ")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	switch answer := strings.ToLower(strings.TrimSpace(line)); answer {
	case "", "none":
		return "", nil
	case "laravel", "symfony":
		return answer, nil
	default:
		return "", fmt.Errorf("init: %q is none, laravel or symfony (or say it with --laravel, --symfony)", answer)
	}
}

func checkInit(dir string, o initOptions) error {
	if exists(filepath.Join(dir, config.Name)) && !o.force {
		return errors.New("cairo.yml is here already: cairo init --force writes it and php.ini again")
	}
	if o.framework == "laravel" && !exists(filepath.Join(dir, "artisan")) {
		return errors.New("no artisan here: run cairo init --laravel in the root directory of a Laravel app")
	}
	if o.framework == "symfony" && !exists(filepath.Join(dir, "public", "index.php")) {
		return errors.New("no public/index.php here: run cairo init --symfony in the root directory of a Symfony app")
	}
	return nil
}

func writeInit(c *cli, dir string, o initOptions, l *lock.Lock) error {
	pin := release.Minor(l.Cairo)
	if exactVersion(o.cairo) {
		pin = bare(l.Cairo)
	}
	files := []newFile{
		{config.Name, scaffold.YAML(scaffold.App{Cairo: pin, PHP: l.PHP, Framework: o.framework}), true},
		{"php.ini", scaffold.PHPIni(), o.force},
	}
	if o.framework == "" {
		files = append(files, newFile{"server.php", scaffold.Server(hasRun(l.Cairo)), false})
	}
	for _, f := range files {
		path := filepath.Join(dir, f.name)
		if exists(path) && !f.overwrite {
			fmt.Fprintf(c.out, "Kept %s\n", f.name)
			continue
		}
		if err := os.WriteFile(path, f.data, 0o644); err != nil {
			return err
		}
		fmt.Fprintf(c.out, "Wrote %s\n", f.name)
	}
	if err := l.Write(filepath.Join(dir, lock.Name)); err != nil {
		return err
	}
	fmt.Fprintf(c.out, "Wrote %s: Cairo %s, PHP %s\n", lock.Name, bare(l.Cairo), l.PHP)
	return ignoreState(dir)
}

// newFile is a file init writes; one that is there is kept unless it may
// be written over.
type newFile struct {
	name      string
	data      []byte
	overwrite bool
}

// ignoreState keeps .cairo, what cairo build makes, out of git.
func ignoreState(dir string) error {
	path := filepath.Join(dir, ".gitignore")
	if !exists(path) && !exists(filepath.Join(dir, ".git")) {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, line := range strings.Split(string(data), "\n") {
		if t := strings.TrimSpace(line); t == "/.cairo/" || t == ".cairo/" || t == ".cairo" || t == "/.cairo" {
			return nil
		}
	}
	if len(data) > 0 && data[len(data)-1] != '\n' {
		data = append(data, '\n')
	}
	return os.WriteFile(path, append(data, "/.cairo/\n"...), 0o644)
}

func nextSteps(c *cli, o initOptions, tag string) {
	fmt.Fprintln(c.out, "\nNext:")
	step := func(cmd, what string) { fmt.Fprintf(c.out, "  %-34s %s\n", cmd, what) }
	if o.octane {
		php := "cairo php"
		if hasRun(tag) {
			php = "cairo run"
		}
		step(php+" artisan octane:start --server=cairo", "serve the app through Octane")
	}
	step(startCommand(tag), "serve the app on http://127.0.0.1:8000 (--watch while you work)")
	step("cairo skills publish"+map[string]string{"laravel": " --laravel", "symfony": " --symfony"}[o.framework], "tell your coding agents how to build on Cairo")
	step("cairo docker", "a Dockerfile for the app's image")
}
