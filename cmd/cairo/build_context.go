package main

import (
	"encoding/csv"
	"encoding/json"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/cairophp/cairo/phpext"

	"github.com/cairophp/cli/internal/lock"
)

// buildContext writes into work the Dockerfile of a build and its context,
// which is what Docker sends the build: the pins of cairo.lock's
// extensions and the app's files that the build reads, each copied through
// an os.Root with no link in it, and nothing else of the app (its .env,
// its .git), which no build has any business reading.
func buildContext(p *project, l *lock.Lock, work string, files []string, dockerfile []byte) (file, dir string, err error) {
	file, dir = filepath.Join(work, "Dockerfile"), filepath.Join(work, "context")
	if err := os.WriteFile(file, dockerfile, 0o644); err != nil {
		return "", "", err
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		return "", "", err
	}
	for _, f := range files {
		if f == lock.Name {
			// The pins alone: what the build reads of the lock.
			data, err := json.MarshalIndent(struct {
				Extensions []phpext.Extension `json:"extensions"`
			}{l.Extensions}, "", "  ")
			if err == nil {
				err = os.WriteFile(filepath.Join(dir, lock.Name), append(data, '\n'), 0o644)
			}
			if err != nil {
				return "", "", err
			}
			continue
		}
		dst := filepath.Join(dir, filepath.FromSlash(f))
		if err := os.MkdirAll(dst, 0o755); err != nil {
			return "", "", err
		}
		rust := exists(filepath.Join(p.dir, filepath.FromSlash(f), "Cargo.toml"))
		if err := phpext.CopyFolder(p.dir, f, dst, func(name string, d fs.DirEntry) bool {
			// Hidden files (.env, .git) and what cargo built are never read.
			return strings.HasPrefix(path.Base(name), ".") || rust && name == "target" && d.IsDir()
		}); err != nil {
			return "", "", err
		}
	}
	return file, dir, nil
}

// outputFlag is docker build's --output of the local exporter into dir, in
// the CSV that Docker reads it as, whatever dir has in it.
func outputFlag(dir string) string {
	var b strings.Builder
	w := csv.NewWriter(&b)
	w.Write([]string{"type=local", "dest=" + dir}) // into a Builder: cannot fail
	w.Flush()
	return strings.TrimSuffix(b.String(), "\n")
}
