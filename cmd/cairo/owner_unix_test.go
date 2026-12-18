//go:build unix

package main

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// another is info as if another user owned it.
type another struct{ os.FileInfo }

func (a another) Sys() any {
	st := *a.FileInfo.Sys().(*syscall.Stat_t)
	st.Uid = uint32(os.Getuid()) + 1
	return &st
}

// The walk up takes the user's cairo.yml, refuses another user's, and stops
// at a directory of another user's, as git does for a repository.
func TestFindConfigTakesOnlyTheUsersFiles(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "work")
	if err := os.Mkdir(work, 0o755); err != nil {
		t.Fatal(err)
	}
	yml := filepath.Join(root, "cairo.yml")
	if err := os.WriteFile(yml, []byte("cairo: \"0.18\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	statAs := func(owned map[string]bool) func(string) (os.FileInfo, error) {
		return func(p string) (os.FileInfo, error) {
			info, err := os.Stat(p)
			if err == nil && owned[p] {
				return another{info}, nil
			}
			return info, err
		}
	}
	if got, err := findConfig(work, os.Stat); got != yml || err != nil {
		t.Errorf("the user's own: %q, %v", got, err)
	}
	if got, err := findConfig(work, statAs(map[string]bool{yml: true})); got != "" || err == nil || !strings.Contains(err.Error(), "another user") {
		t.Errorf("another user's cairo.yml: %q, %v; want it refused", got, err)
	}
	if got, err := findConfig(work, statAs(map[string]bool{root: true})); got != "" || err != nil {
		t.Errorf("a directory of another user's on the way: %q, %v; want the walk stopped there", got, err)
	}
}

// A socket in a directory that others may use, or that is a link, could
// be another user's: refused. One in the user's own 0700 directory is not.
func TestCheckSocket(t *testing.T) {
	for _, c := range []struct {
		mode os.FileMode
		ok   bool
	}{{0o700, true}, {0o755, false}, {0o777, false}} {
		dir := filepath.Join(t.TempDir(), "run")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		os.Chmod(dir, c.mode)
		path := filepath.Join(dir, "a.sock")
		ln, err := net.Listen("unix", path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ln.Close() })
		if err := checkSocket(path); (err == nil) != c.ok {
			t.Errorf("directory %v: %v", c.mode, err)
		}
	}
	file := filepath.Join(t.TempDir(), "x")
	os.WriteFile(file, nil, 0o600)
	os.Chmod(filepath.Dir(file), 0o700)
	if err := checkSocket(file); err == nil {
		t.Error("a file that is no socket was taken for one")
	}
}
