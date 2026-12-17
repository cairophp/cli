package main

import (
	"context"
	"errors"
	"os"

	"github.com/cairophp/cli/internal/store"
)

// forward is a command of the runtime's own (serve, php, funcs), run on the
// app's runtime with its cairo.yml.
func forward(name string) command {
	return func(ctx context.Context, c *cli, args []string) error {
		p, err := findProject()
		if errors.Is(err, errNoProject) && name == "php" {
			return phpOutsideAnApp(args)
		}
		if err != nil {
			return err
		}
		r, err := c.runnerFor(ctx, p)
		if err != nil {
			return err
		}
		return r.run(append([]string{name}, args...), false, name == "serve")
	}
}

// phpOutsideAnApp is cairo php where no app is: PHP's command line of the
// newest runtime installed, as php would be.
func phpOutsideAnApp(args []string) error {
	installed, err := store.Installed()
	if err != nil {
		return err
	}
	if len(installed) == 0 || !store.Native() {
		return errNoProject
	}
	newest := installed[len(installed)-1]
	return start(newest.Path, append([]string{"cairo-runtime", "php"}, args...), os.Environ(), false)
}
