// Package tarx unpacks the skills archive of a Cairo release: regular files
// and directories only, each inside the directory it is unpacked into
// (os.Root refuses a path that leaves it, and a link on the way), within a
// bound on their number and size.
package tarx

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
)

const (
	maxFiles = 4096
	maxBytes = 256 << 20
)

// Skills unpacks from the archive at file the skill directories that keep
// names (cairo, cairo-laravel) into each of dirs, and returns the
// directories it wrote. A file of a skill is replaced; any other file is
// left alone.
func Skills(file string, keep []string, dirs []string) ([]string, error) {
	var written []string
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return written, err
		}
		got, err := unpack(file, keep, dir)
		if err != nil {
			return written, fmt.Errorf("%s: %w", dir, err)
		}
		for _, skill := range got {
			written = append(written, dir+"/"+skill)
		}
	}
	return written, nil
}

func unpack(file string, keep []string, dir string) ([]string, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	tr := tar.NewReader(gz)
	var files int
	var total int64
	seen := map[string]bool{}
	var skills []string
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return skills, nil
		}
		if err != nil {
			return skills, err
		}
		name, ok := clean(h.Name)
		if !ok {
			return skills, fmt.Errorf("archive: %q is not a path inside it", h.Name)
		}
		if name == "" {
			continue
		}
		top, _, _ := strings.Cut(name, "/")
		if !wanted(top, keep) {
			continue
		}
		if !seen[top] {
			seen[top] = true
			skills = append(skills, top)
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := root.MkdirAll(name, 0o755); err != nil {
				return skills, err
			}
		case tar.TypeReg:
			if files++; files > maxFiles {
				return skills, fmt.Errorf("archive: more than %d files", maxFiles)
			}
			if total += h.Size; total > maxBytes {
				return skills, fmt.Errorf("archive: more than %d bytes", maxBytes)
			}
			if err := root.MkdirAll(path.Dir(name), 0o755); err != nil {
				return skills, err
			}
			if err := write(root, name, tr, h.Size); err != nil {
				return skills, err
			}
		default:
			return skills, fmt.Errorf("archive: %s is neither a file nor a directory", name)
		}
	}
}

func write(root *os.Root, name string, r io.Reader, size int64) error {
	out, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	_, err = io.CopyN(out, r, size)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}

// clean is name as a relative path inside the archive ("" for its root),
// or false for one that is absolute or climbs out.
func clean(name string) (string, bool) {
	if strings.HasPrefix(name, "/") || strings.Contains(name, "\\") {
		return "", false
	}
	c := path.Clean(name)
	if c == "." {
		return "", true
	}
	if c == ".." || strings.HasPrefix(c, "../") {
		return "", false
	}
	return c, true
}

func wanted(top string, keep []string) bool {
	for _, k := range keep {
		if top == k {
			return true
		}
	}
	return false
}
