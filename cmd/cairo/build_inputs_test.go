package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// What cairo build made is the app's runtime for as long as the folders it
// was built from are what they were: the app's own extension, Go module and
// Rust package. A file of one that changed is a runtime to build again; a
// file that was written again as it was, a hidden file and what cargo built
// are not.
func TestABuildFollowsItsFolders(t *testing.T) {
	e := newEnv(t)
	e.sources()
	e.fakeDocker()
	app := t.TempDir()
	e.must(app, "init", "--cairo", "0.19", "--php", "8.4", "--no-composer")
	write(t, app, "ext/hello/config.m4", "PHP_ARG_ENABLE([hello], [hello])\nPHP_NEW_EXTENSION(hello, hello.c, $ext_shared)\n")
	write(t, app, "ext/hello/hello.c", "/* hello */\n")
	write(t, app, "native/go.mod", "module example.com/native\n")
	write(t, app, "native/native.go", "package native\n")
	write(t, app, "rustlib/Cargo.toml", "[package]\nname = \"rustlib\"\n")
	write(t, app, "rustlib/src/lib.rs", "// lib\n")
	e.must(app, "ext", "add", "--folder", "ext/hello")
	yml := read(t, filepath.Join(app, "cairo.yml"))
	if !strings.Contains(yml, "\nbuild:\n") {
		t.Fatalf("cairo.yml has no build:\n%s", yml)
	}
	write(t, app, "cairo.yml", strings.Replace(yml, "\nbuild:\n", "\nbuild:\n  go:\n    - native\n  rust: rustlib\n", 1))
	e.must(app, "build")
	served := func(what string) {
		t.Helper()
		contains(t, what, e.must(app, "serve"), "the built runtime: serve")
	}
	served("after the build")

	// The same files, written again: a checkout does that.
	later := time.Now().Add(time.Hour)
	for _, f := range []string{"ext/hello/hello.c", "native/native.go", "rustlib/src/lib.rs"} {
		write(t, app, f, read(t, filepath.Join(app, filepath.FromSlash(f))))
		if err := os.Chtimes(filepath.Join(app, filepath.FromSlash(f)), later, later); err != nil {
			t.Fatal(err)
		}
	}
	served("files written again as they were")
	looks := read(t, filepath.Join(app, ".cairo", "build.json"))
	served("a second time")
	if again := read(t, filepath.Join(app, ".cairo", "build.json")); again != looks {
		t.Errorf("build.json was written again for files that look the same:\n%s\n%s", looks, again)
	}

	// What the build is not sent.
	write(t, app, "native/.env", "SECRET=1\n")
	write(t, app, "rustlib/target/debug/librustlib.a", "built\n")
	served("a hidden file and cargo's target")

	for _, f := range []string{"ext/hello/hello.c", "native/native.go", "rustlib/src/lib.rs"} {
		before := read(t, filepath.Join(app, filepath.FromSlash(f)))
		write(t, app, f, before+"// changed\n")
		e.fails(app, "a folder it names has changed since: run cairo build", "serve")
		contains(t, "doctor", e.must(app, "doctor"), "not built for this cairo.yml: cairo build")
		write(t, app, f, before)
		served(f + " as it was")
	}
	write(t, app, "native/more.go", "package native\n")
	e.fails(app, "run cairo build", "serve")
	e.must(app, "build")
	served("built again")

	// A folder that is gone says so.
	if err := os.RemoveAll(filepath.Join(app, "rustlib")); err != nil {
		t.Fatal(err)
	}
	e.fails(app, "build.rust", "serve")
}
