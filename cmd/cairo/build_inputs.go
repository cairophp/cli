package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/cairophp/cairo/config"
	"github.com/cairophp/cairo/phpext"

	"github.com/cairophp/cli/internal/lock"
)

// buildFolders are the app's folders that a build reads, relative with
// slashes: an extension's, a Go module's and the Rust package's.
func (p *project) buildFolders(l *lock.Lock) ([]string, error) {
	_, files, err := builderArgs(p, l)
	if err != nil {
		return nil, err
	}
	var folders []string
	for _, f := range files {
		if f != lock.Name {
			folders = append(folders, f)
		}
	}
	return folders, nil
}

// notSent says what of the app's folder a build is not sent and so does
// not depend on: hidden files (.env, .git), and what cargo built.
func (p *project) notSent(folder string) func(name string, d fs.DirEntry) bool {
	rust := exists(filepath.Join(p.dir, filepath.FromSlash(folder), "Cargo.toml"))
	return func(name string, d fs.DirEntry) bool {
		return strings.HasPrefix(path.Base(name), ".") || rust && name == "target" && d.IsDir()
	}
}

// filesOf calls file for each file of the app's folder that a build is
// sent, in order, by the rules the folder is copied with (phpext.CopyFolder).
func (p *project) filesOf(folder string, file func(name string, info fs.FileInfo)) error {
	app, err := os.OpenRoot(p.dir)
	if err != nil {
		return err
	}
	defer app.Close()
	from, err := app.OpenRoot(filepath.FromSlash(folder))
	if err != nil {
		return fmt.Errorf("the app's folder %s: %w", folder, err)
	}
	defer from.Close()
	skip, count := p.notSent(folder), 0
	return fs.WalkDir(from.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || name == "." {
			return err
		}
		if skip(name, d) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if count++; count > phpext.DefaultLimits.Files {
			return fmt.Errorf("the app's folder %s has more than %d entries", folder, phpext.DefaultLimits.Files)
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("the app's folder %s: %s is a link or a special file", folder, name)
		}
		file(name, info)
		return nil
	})
}

// settings is what cairo.yml and the lock say an own runtime is made of.
type settings struct {
	Cairo, PHP string
	Build      config.Build
	Pins       []phpext.Extension
	// The app's folders that the build reads, each by the hash of its
	// files (go.sum's h1) or by how they look (names, sizes, times). No
	// folder: no key, and the sum is what it was before folders counted.
	Folders map[string]string `json:",omitempty"`
}

func (s settings) sum() string {
	data, _ := json.Marshal(s)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// inputsOf is what an own runtime is made of: when it changes, the
// runtime is built again. A pin that cairo ext update moved is a change,
// and so is a file of a folder the build reads: the app's own Go module,
// Rust package or extension.
func (p *project) inputsOf(l *lock.Lock) (string, error) {
	return p.sumWith(l, func(folder string) (string, error) {
		var files []string
		if err := p.filesOf(folder, func(name string, _ fs.FileInfo) { files = append(files, name) }); err != nil {
			return "", err
		}
		return phpext.FilesHash(filepath.Join(p.dir, filepath.FromSlash(folder)), files)
	})
}

// looksOf is inputsOf by how the folders' files look, with no file read:
// their names, sizes and times. The same look is the same inputs; another
// look says nothing (a checkout writes the same file again).
func (p *project) looksOf(l *lock.Lock) (string, error) {
	return p.sumWith(l, func(folder string) (string, error) {
		h := sha256.New()
		err := p.filesOf(folder, func(name string, info fs.FileInfo) {
			fmt.Fprintf(h, "%q %d %d\n", name, info.Size(), info.ModTime().UnixNano())
		})
		return "looks:" + hex.EncodeToString(h.Sum(nil)), err
	})
}

func (p *project) sumWith(l *lock.Lock, of func(folder string) (string, error)) (string, error) {
	folders, err := p.buildFolders(l)
	if err != nil {
		return "", err
	}
	s := settings{Cairo: l.Cairo, PHP: l.PHP, Build: p.file.Build, Pins: l.Extensions}
	for _, f := range folders {
		if s.Folders == nil {
			s.Folders = map[string]string{}
		}
		if s.Folders[f], err = of(f); err != nil {
			return "", err
		}
	}
	return s.sum(), nil
}

// current says whether b, what cairo build made, was made of what the app
// has now. Every command asks, so the folders are read only when they look
// different from when they were last compared.
func (p *project) current(l *lock.Lock, b *built) (bool, error) {
	if b == nil {
		return false, nil
	}
	looks, err := p.looksOf(l)
	if err != nil {
		return false, err
	}
	if b.Looks == looks {
		return true, nil
	}
	inputs, err := p.inputsOf(l)
	if err != nil || inputs != b.Inputs {
		return false, err
	}
	// The same files with other times: remembered, when the file can be
	// written.
	b.Looks = looks
	_ = p.writeBuilt(b)
	return true, nil
}
