package main

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/cairophp/cairo/phpext"

	"github.com/cairophp/cli/internal/lock"
)

// A build's context is the pins and the folders it reads, without what
// no build reads: hidden files and what cargo built.
func TestBuildContext(t *testing.T) {
	app, work := t.TempDir(), t.TempDir()
	write(t, app, ".env", "SECRET=1")
	write(t, app, "cairo.lock", `{"cairo": "0.19.0", "extensions": []}`)
	write(t, app, "ext/hello/config.m4", "PHP_ARG_ENABLE(hello)")
	write(t, app, "ext/hello/.git/HEAD", "ref")
	write(t, app, "ext/hello/src/.env", "SECRET=1")
	write(t, app, "rust/lib/Cargo.toml", "[package]")
	write(t, app, "rust/lib/src/lib.rs", "")
	write(t, app, "rust/lib/target/release/libx.a", "")
	write(t, app, "go/billing/go.mod", "module billing")
	write(t, app, "go/billing/target/target.go", "package target")

	l := &lock.Lock{Extensions: []phpext.Extension{{Name: "hello", Path: "ext/hello"}}}
	file, dir, err := buildContext(&project{dir: app}, l, work,
		[]string{lock.Name, "ext/hello", "rust/lib", "go/billing"}, []byte("FROM scratch\n"))
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(file); string(data) != "FROM scratch\n" {
		t.Errorf("Dockerfile: %q", data)
	}
	want := []string{
		"cairo.lock",
		"ext/hello/config.m4",
		"go/billing/go.mod",
		"go/billing/target/target.go",
		"rust/lib/Cargo.toml",
		"rust/lib/src/lib.rs",
	}
	if got := listing(t, dir); !slices.Equal(got, want) {
		t.Errorf("context:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	data, err := os.ReadFile(filepath.Join(dir, "cairo.lock"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "0.19.0") || !strings.Contains(string(data), `"path": "ext/hello"`) {
		t.Errorf("the lock of the context is not its pins alone:\n%s", data)
	}
}

// A link in a folder is refused, wherever it points.
func TestBuildContextRefusesLinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need a privilege on Windows")
	}
	app := t.TempDir()
	write(t, app, "ext/hello/config.m4", "")
	if err := os.Symlink(filepath.Join(app, ".env"), filepath.Join(app, "ext/hello/env")); err != nil {
		t.Fatal(err)
	}
	_, _, err := buildContext(&project{dir: app}, &lock.Lock{}, t.TempDir(), []string{"ext/hello"}, nil)
	if err == nil || !strings.Contains(err.Error(), "link") {
		t.Fatalf("a link was copied: %v", err)
	}
}

func TestOutputFlag(t *testing.T) {
	for dir, want := range map[string]string{
		"/tmp/out":     "type=local,dest=/tmp/out",
		"/tmp/a,b":     `type=local,"dest=/tmp/a,b"`,
		`/tmp/say "x"`: `type=local,"dest=/tmp/say ""x"""`,
	} {
		if got := outputFlag(dir); got != want {
			t.Errorf("outputFlag(%q) = %s, want %s", dir, got, want)
		}
	}
}
