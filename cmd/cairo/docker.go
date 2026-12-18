package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/cairophp/cli/internal/scaffold"
)

// dockerCommand writes the Dockerfile of the app's production image, and
// a .dockerignore, from cairo.yml and cairo.lock.
func dockerCommand(ctx context.Context, c *cli, args []string) error {
	fs := flag.NewFlagSet("docker", flag.ContinueOnError)
	force := fs.Bool("force", false, "write the Dockerfile and .dockerignore again where they are")
	if err := fs.Parse(args); err != nil {
		return err
	}
	p, err := findProject()
	if err != nil {
		return err
	}
	l, err := c.locked(ctx, p)
	if err != nil {
		return err
	}
	img, err := imageOf(p, l)
	if err != nil {
		return err
	}
	if img.Composer {
		img.ComposerImage = c.byDigest(ctx, scaffold.ComposerImage)
	}
	dockerfile := filepath.Join(p.dir, "Dockerfile")
	if exists(dockerfile) && !*force {
		return fmt.Errorf("%s is there already: cairo docker --force writes it again", relTo(".", dockerfile))
	}
	if err := os.WriteFile(dockerfile, scaffold.Dockerfile(img), 0o644); err != nil {
		return err
	}
	fmt.Fprintln(c.out, "Wrote Dockerfile")
	ignore := filepath.Join(p.dir, ".dockerignore")
	if exists(ignore) && !*force {
		fmt.Fprintln(c.out, "Kept .dockerignore")
	} else if err := os.WriteFile(ignore, scaffold.DockerIgnore(), 0o644); err != nil {
		return err
	} else {
		fmt.Fprintln(c.out, "Wrote .dockerignore")
	}
	fmt.Fprintln(c.out, "\n  docker build -t my-app .\n  docker run --rm -p 8080:8080 my-app")
	return nil
}
