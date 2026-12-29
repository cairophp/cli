package main

import (
	"context"
	"errors"
	"os"

	"github.com/cairophp/cli/internal/store"
)

// forward is a command of the runtime's own (run, serve, php, funcs), run on the
// app's runtime with its cairo.yml.
func forward(name string) command {
	return func(ctx context.Context, c *cli, args []string) error {
		p, err := findProject()
		if errors.Is(err, errNoProject) {
			return outsideAnApp(name, args)
		}
		if err != nil {
			return err
		}
		r, err := c.runnerFor(ctx, p)
		if err != nil {
			return err
		}
		if err := hasCommand(name, r.l.Cairo); err != nil {
			return err
		}
		return r.run(append([]string{name}, args...), false, name == "serve" || name == "run" && p.serves(args))
	}
}

// outsideAnApp runs a command where no cairo.yml is on the newest runtime
// installed: cairo run of any file or folder, cairo php of a script, and
// cairo serve of a file or a folder named (what Laravel's cairo:serve and
// Octane's driver run).
func outsideAnApp(name string, args []string) error {
	installed, err := store.Installed()
	if err != nil {
		return err
	}
	if len(installed) == 0 || !store.Native() {
		return errors.New("no cairo.yml here or above, and no runtime installed: cairo init sets the app up")
	}
	newest := installed[len(installed)-1]
	if err := hasCommand(name, newest.Tag); err != nil {
		return err
	}
	return start(newest.Path, append([]string{"cairo-runtime", name}, args...), os.Environ(), false)
}
