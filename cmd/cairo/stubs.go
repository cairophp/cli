package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/cairophp/cli/internal/lock"
	"github.com/cairophp/cli/internal/release"
)

// stubsCommand requires cairophp/stubs of the app's Cairo as a dev
// package, so that the IDE and PHPStan know the Cairo\ API.
func stubsCommand(ctx context.Context, c *cli, args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("stubs takes no argument: %q", args[0])
	}
	p, err := findProject()
	if err != nil {
		return err
	}
	if !exists(filepath.Join(p.dir, "composer.json")) {
		return fmt.Errorf("no composer.json in %s: the stubs are a Composer package (composer init makes one)", p.dir)
	}
	l, err := c.locked(ctx, p)
	if err != nil {
		return err
	}
	return c.requireStubs(ctx, p, l)
}

func (c *cli) requireStubs(ctx context.Context, p *project, l *lock.Lock) error {
	return c.runSteps(ctx, p.dir, []step{{"composer", "require", "--dev", "cairophp/stubs:^" + release.Minor(l.Cairo)}}, false)
}

// requiresStubs says whether the app's composer.json requires the stubs.
func requiresStubs(dir string) bool {
	data, err := os.ReadFile(filepath.Join(dir, "composer.json"))
	if err != nil {
		return false
	}
	var composer struct {
		Require    map[string]string `json:"require"`
		RequireDev map[string]string `json:"require-dev"`
	}
	if json.Unmarshal(data, &composer) != nil {
		return false
	}
	_, dev := composer.RequireDev["cairophp/stubs"]
	_, prod := composer.Require["cairophp/stubs"]
	return dev || prod
}
