package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// step is a command a setup runs: composer, or the CLI itself.
type step []string

// String is the step as a shell line, for the developer to run by hand.
func (s step) String() string {
	quoted := make([]string, len(s))
	for i, a := range s {
		if strings.ContainsAny(a, `\ '"$`) {
			a = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
		quoted[i] = a
	}
	return strings.Join(quoted, " ")
}

// setUpFramework adds the Cairo package of the app's framework.
func (c *cli) setUpFramework(ctx context.Context, dir string, o initOptions) error {
	var steps []step
	switch o.framework {
	case "laravel":
		require := step{"composer", "require", "cairophp/laravel"}
		if o.octane {
			require = append(require, "laravel/octane", "cairophp/laravel-octane")
		}
		steps = []step{require, {"cairo", "php", "artisan", "cairo:install"}}
	case "symfony":
		steps = []step{
			{"composer", "require", "cairophp/symfony-runtime"},
			{"composer", "config", "extra.runtime.class", `Cairo\Symfony\Runtime`},
			{"composer", "dump-autoload"},
		}
	}
	return c.runSteps(ctx, dir, steps, o.noComposer)
}

// runSteps runs each step in dir, or prints them all when Composer is not
// to be run or not there.
func (c *cli) runSteps(ctx context.Context, dir string, steps []step, noComposer bool) error {
	if len(steps) == 0 {
		return nil
	}
	if _, err := exec.LookPath("composer"); err != nil || noComposer {
		if !noComposer {
			fmt.Fprintln(c.out, "Composer was not found. Run these to finish:")
		} else {
			fmt.Fprintln(c.out, "Run these to finish:")
		}
		for _, s := range steps {
			fmt.Fprintln(c.out, "  "+s.String())
		}
		return nil
	}
	for _, s := range steps {
		fmt.Fprintln(c.out, "> "+s.String())
		if err := c.runStep(ctx, dir, s); err != nil {
			return fmt.Errorf("%s: %w", s, err)
		}
	}
	return nil
}

func (c *cli) runStep(ctx context.Context, dir string, s step) error {
	name := s[0]
	if name == "cairo" {
		self, err := os.Executable()
		if err != nil {
			return err
		}
		name = self
	}
	cmd := exec.CommandContext(ctx, name, s[1:]...)
	cmd.Dir, cmd.Stdin, cmd.Stdout, cmd.Stderr = dir, os.Stdin, c.out, c.errw
	return cmd.Run()
}
