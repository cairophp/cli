//go:build unix

package main

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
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
			info, err := os.Lstat(p)
			if err == nil && owned[p] {
				return another{info}, nil
			}
			return info, err
		}
	}
	if got, err := findConfig(work, os.Lstat); got != yml || err != nil {
		t.Errorf("the user's own: %q, %v", got, err)
	}
	if got, err := findConfig(work, statAs(map[string]bool{yml: true})); got != "" || err == nil || !strings.Contains(err.Error(), "another user") {
		t.Errorf("another user's cairo.yml: %q, %v; want it refused", got, err)
	}
	if got, err := findConfig(work, statAs(map[string]bool{root: true})); got != "" || err != nil {
		t.Errorf("a directory of another user's on the way: %q, %v; want the walk stopped there", got, err)
	}
}

// as is info as if user uid owned it, with mode perm.
type as struct {
	os.FileInfo
	uid  uint32
	perm os.FileMode
}

func (a as) Sys() any {
	st := *a.FileInfo.Sys().(*syscall.Stat_t)
	st.Uid = a.uid
	return &st
}

func (a as) Mode() os.FileMode {
	return a.FileInfo.Mode()&^(os.ModePerm|os.ModeSetgid|os.ModeSticky) | a.perm
}

// The walk up stops at a directory of root's that others may write, as a
// shared /srv or /tmp, and says so where a cairo.yml is there; it goes on
// through one that only root may write. The user's own directory it goes
// through whatever its mode.
func TestFindConfigStopsAtAFolderOthersMayWrite(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "work")
	if err := os.Mkdir(work, 0o755); err != nil {
		t.Fatal(err)
	}
	yml := filepath.Join(root, "cairo.yml")
	if err := os.WriteFile(yml, []byte("cairo: \"0.18\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		dir  string
		perm os.FileMode
		root bool
		want string
		says string // the error, where it stops at a cairo.yml
	}{
		{root, os.ModeSetgid | 0o775, true, "", "a folder that others may write (" + root + " -rwxrwxr-x)"},
		{root, os.ModeSticky | 0o777, true, "", "CAIRO_CONFIG=" + yml + " uses it"},
		{root, 0o757, true, "", "others may write"},
		{root, 0o755, true, yml, ""},
		{root, 0o777, false, yml, ""},
		{work, os.ModeSetgid | 0o775, true, "", ""}, // no cairo.yml there: silent
	} {
		lstat := func(p string) (os.FileInfo, error) {
			info, err := os.Lstat(p)
			if err != nil || p != c.dir {
				return info, err
			}
			uid := uint32(os.Getuid())
			if c.root {
				uid = 0
			}
			return as{info, uid, c.perm}, nil
		}
		got, err := findConfig(work, lstat)
		if got != c.want || (err == nil) != (c.says == "") || err != nil && !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s at %v (root's: %v): %q, %v; want %q, %q", filepath.Base(c.dir), c.perm, c.root, got, err, c.want, c.says)
		}
	}
}

// A cairo.yml that is a link another user made is refused, whatever it
// links to; a link of the user's own is followed.
func TestFindConfigRefusesALinkOfAnotherUsers(t *testing.T) {
	work := t.TempDir()
	mine := filepath.Join(t.TempDir(), "cairo.yml")
	if err := os.WriteFile(mine, []byte("cairo: \"0.18\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(work, "cairo.yml")
	if err := os.Symlink(mine, link); err != nil {
		t.Fatal(err)
	}
	if got, err := findConfig(work, os.Lstat); got != link || err != nil {
		t.Errorf("the user's own link: %q, %v", got, err)
	}
	lstat := func(p string) (os.FileInfo, error) {
		info, err := os.Lstat(p)
		if err == nil && p == link {
			return another{info}, nil
		}
		return info, err
	}
	if got, err := findConfig(work, lstat); got != "" || err == nil || !strings.Contains(err.Error(), "another user") {
		t.Errorf("another user's link: %q, %v; want it refused", got, err)
	}
}

// cairo.yml and cairo.lock are read only when the file opened is a file:
// a FIFO, or a link of the user's own to one, is refused without waiting
// for a writer.
func TestOpenOwnTakesOnlyAFile(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "cairo.lock")
	if err := syscall.Mkfifo(fifo, 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "cairo.yml")
	if err := os.Symlink(fifo, link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{fifo, link} {
		done := make(chan error, 1)
		go func() { _, err := readOwn(path); done <- err }()
		select {
		case err := <-done:
			if err == nil || !strings.Contains(err.Error(), "not a file") {
				t.Errorf("%s: %v; want it refused", filepath.Base(path), err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: still waiting for a writer", filepath.Base(path))
		}
	}
	file := filepath.Join(dir, "own")
	if err := os.WriteFile(file, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	if data, err := readOwn(file); string(data) != "mine" || err != nil {
		t.Errorf("the user's own file: %q, %v", data, err)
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

// build.json is written through a file of its own that is then renamed
// over it: a link at its name is replaced, and what it named is untouched.
func TestWriteBuiltFollowsNoLink(t *testing.T) {
	p := &project{dir: t.TempDir()}
	other := filepath.Join(t.TempDir(), "other-file")
	if err := os.WriteFile(other, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(p.statePath(""), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, p.statePath(builtFile)); err != nil {
		t.Fatal(err)
	}
	if err := p.writeBuilt(&built{Kind: "binary", Cairo: "v0.19.0", PHP: "8.6"}); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(other); string(data) != "mine" {
		t.Errorf("the file the link named: %q", data)
	}
	if info, err := os.Lstat(p.statePath(builtFile)); err != nil || !info.Mode().IsRegular() {
		t.Errorf("build.json: %v, %v; want a file", info, err)
	}
}

// CAIRO_CONFIG names the file, as it does for the runtime: it is read as a
// file of the walk's is, from wherever the command runs, and one that is
// not there or is refused is an error that names it, never a walk.
func TestCairoConfigNamesTheFile(t *testing.T) {
	app := t.TempDir()
	yml := filepath.Join(app, "cairo.yml")
	if err := os.WriteFile(yml, []byte("cairo: \"0.18\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	here := t.TempDir()
	if err := os.WriteFile(filepath.Join(here, "cairo.yml"), []byte("cairo: \"0.17\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(here)
	rel, _ := filepath.Rel(here, yml)
	for _, named := range []string{yml, rel} {
		t.Setenv("CAIRO_CONFIG", named)
		if p, err := findProject(); err != nil || p.dir != app || p.yml() != yml {
			t.Errorf("CAIRO_CONFIG=%s: %+v, %v", named, p, err)
		}
	}
	fifo := filepath.Join(app, "fifo.yml")
	if err := syscall.Mkfifo(fifo, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, named := range []string{filepath.Join(app, "none.yml"), fifo} {
		t.Setenv("CAIRO_CONFIG", named)
		if p, err := findProject(); err == nil || !strings.Contains(err.Error(), "CAIRO_CONFIG") || !strings.Contains(err.Error(), named) {
			t.Errorf("CAIRO_CONFIG=%s: %+v, %v; want an error that names it", named, p, err)
		}
	}
}
