package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

var cliBinary string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "cairo-cli-test")
	if err != nil {
		panic(err)
	}
	cliBinary = filepath.Join(dir, "cairo")
	build := exec.Command("go", "build", "-ldflags", "-X main.version=v0.1.0", "-o", cliBinary, ".")
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		panic(err)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// env is a machine for the CLI: its own CAIRO_HOME, the fake GitHub.
type env struct {
	t    *testing.T
	gh   *fakeGitHub
	home string
	vars []string
}

func newEnv(t *testing.T) *env {
	if runtime.GOOS != "linux" {
		t.Skip("the runtime runs on the machine on Linux only")
	}
	e := &env{t: t, gh: newFakeGitHub(t), home: t.TempDir()}
	e.vars = append(os.Environ(),
		"CAIRO_HOME="+e.home, "CAIRO_GITHUB_API="+e.gh.URL, "CAIRO_GITHUB_URL="+e.gh.URL, "CAIRO_REGISTRY_URL="+e.gh.URL, "CAIRO_DOCKERHUB_URL="+e.gh.URL,
		"CAIRO_RUNTIME=", "CAIRO_REQUIRE_ATTESTATION=", "CAIRO_CONFIG=", "CAIRO_BINARY=", "GITHUB_TOKEN=", "XDG_RUNTIME_DIR="+t.TempDir())
	return e
}

// run runs the CLI in dir and returns what it printed, and whether it
// ended well.
func (e *env) run(dir string, args ...string) (string, bool) {
	e.t.Helper()
	cmd := exec.Command(cliBinary, args...)
	cmd.Dir, cmd.Env, cmd.Stdin = dir, e.vars, strings.NewReader("")
	out, err := cmd.CombinedOutput()
	return string(out), err == nil
}

func (e *env) must(dir string, args ...string) string {
	e.t.Helper()
	out, ok := e.run(dir, args...)
	if !ok {
		e.t.Fatalf("cairo %s failed:\n%s", strings.Join(args, " "), out)
	}
	return out
}

func (e *env) fails(dir string, want string, args ...string) {
	e.t.Helper()
	out, ok := e.run(dir, args...)
	if ok || !strings.Contains(out, want) {
		e.t.Fatalf("cairo %s: want a failure that says %q, got (ok %v):\n%s", strings.Join(args, " "), want, ok, out)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func contains(t *testing.T, what, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("%s lacks %q:\n%s", what, want, text)
		}
	}
}

func TestInitServeAndUpgrade(t *testing.T) {
	e := newEnv(t)
	app := t.TempDir()
	out := e.must(app, "init", "--cairo", "0.18", "--php", "8.4", "--no-composer")
	contains(t, "init", out, "Wrote cairo.yml", "Wrote php.ini", "Wrote server.php", "Cairo 0.18.0, PHP 8.4", "cairo serve")
	contains(t, "cairo.yml", read(t, filepath.Join(app, "cairo.yml")), `cairo: "0.18"`, `php: "8.4"`, "php_ini: php.ini", "entry: server.php")
	contains(t, "php.ini", read(t, filepath.Join(app, "php.ini")), "opcache.validate_timestamps = 0", "expose_php = Off")
	runtimePath := filepath.Join(e.home, "runtimes", "v0.18.0", "php8.4", "cairo-runtime")
	if _, err := os.Stat(runtimePath); err != nil {
		t.Fatalf("the runtime is not installed: %v", err)
	}
	e.fails(app, "cairo.yml is here already", "init", "--no-composer")

	sub := filepath.Join(app, "public")
	os.Mkdir(sub, 0o755)
	out = e.must(sub, "serve", "--watch")
	contains(t, "serve", out, "runtime v0.18.0: serve --watch config="+filepath.Join(app, "cairo.yml"), "binary="+runtimePath)
	contains(t, "php", e.must(app, "php", "-r", "echo 1;"), "runtime v0.18.0: php -r echo 1;")

	out = e.must(app, "upgrade")
	contains(t, "upgrade", out, "Cairo 0.19.0, PHP 8.4", "releases/tag/v0.19.0")
	contains(t, "cairo.yml", read(t, filepath.Join(app, "cairo.yml")), `cairo: "0.19"`, "# The Cairo release")
	contains(t, "cairo.lock", read(t, filepath.Join(app, "cairo.lock")), `"cairo": "v0.19.0"`, "cairo-php8.4-linux-amd64", `"image": "ghcr.io/cairophp/cairo:0.19.0-php8.4@`+fakeDigest+`"`,
		`"native": "ghcr.io/cairophp/cairo:0.19.0-php8.4-trixie@`+fakeDigest+`"`,
		`"builder-rust": "ghcr.io/cairophp/cairo-builder:0.19.0-php8.4-rust@`+fakeDigest+`"`)
	contains(t, "serve", e.must(app, "serve"), "runtime v0.19.0: serve")
	contains(t, "upgrade", e.must(app, "upgrade"), "on Cairo 0.19.0 already")
	contains(t, "version", e.must(app, "version"), "cairo CLI 0.1.0", "Cairo 0.19.0, PHP 8.4")
}

func TestTheLockFollowsTheFile(t *testing.T) {
	e := newEnv(t)
	app := t.TempDir()
	e.must(app, "init", "--cairo", "0.18.0", "--no-composer")
	yml := filepath.Join(app, "cairo.yml")
	contains(t, "cairo.yml", read(t, yml), `cairo: "0.18.0"`, `php: "8.5"`)
	os.WriteFile(yml, []byte(strings.Replace(read(t, yml), `cairo: "0.18.0"`, `cairo: "0.19"`, 1)), 0o644)
	contains(t, "install", e.must(app, "install"), "Locked Cairo 0.19.0 for PHP 8.5", "cairo-runtime")

	// A runtime that is not the file the lock names is not run.
	path := filepath.Join(e.home, "runtimes", "v0.19.0", "php8.5", "cairo-runtime")
	os.WriteFile(path, []byte("#!/bin/sh\necho changed\n"), 0o755)
	e.fails(app, "the lock says", "install")
}

func TestUpgradeCLI(t *testing.T) {
	e := newEnv(t)
	self := filepath.Join(t.TempDir(), "cairo")
	data, _ := os.ReadFile(cliBinary)
	os.WriteFile(self, data, 0o755)
	cmd := exec.Command(self, "upgrade", "--cli")
	cmd.Env = e.vars
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("upgrade --cli: %v\n%s", err, out)
	}
	contains(t, "upgrade --cli", string(out), "from 0.1.0 to 0.2.0")
	if got := read(t, self); got != "#!/bin/sh\necho the new cli\n" {
		t.Fatalf("the CLI is now %q", got)
	}
	e.fails(t.TempDir(), "takes no version", "upgrade", "--cli", "0.3")
}

func TestExtensions(t *testing.T) {
	e := newEnv(t)
	app := t.TempDir()
	e.must(app, "init", "--cairo", "0.18", "--php", "8.4", "--no-composer")
	contains(t, "ext add", e.must(app, "ext", "add", "ctype"), "has it already")
	e.fails(app, "cairo ext add --pecl redis", "ext", "add", "redis")
	e.fails(app, "not an extension's name", "ext", "add", "--pecl", "redis;rm")
	contains(t, "ext add", e.must(app, "ext", "add", "intl", "gd"), "Added intl, gd", "run cairo build")
	contains(t, "ext add", e.must(app, "ext", "add", "--pecl", "redis-6.1.0"), "Added redis-6.1.0")
	contains(t, "cairo.yml", read(t, filepath.Join(app, "cairo.yml")), "build:\n  extensions:\n    - intl\n    - gd\n  pecl:\n    - redis-6.1.0")
	e.fails(app, "run cairo build", "serve")
	contains(t, "docker", e.must(app, "docker"), "Wrote Dockerfile", "Wrote .dockerignore")
	contains(t, "Dockerfile", read(t, filepath.Join(app, "Dockerfile")), "FROM ghcr.io/cairophp/cairo:0.18.0-php8.4-trixie@"+fakeDigest+"\n", "docker-php-ext-install", "pecl install redis-6.1.0")
	e.fails(app, "cairo docker --force", "docker")
	contains(t, "ext remove", e.must(app, "ext", "remove", "intl", "gd", "redis"), "Removed intl, gd, redis-6.1.0")
	if strings.Contains(read(t, filepath.Join(app, "cairo.yml")), "build:") {
		t.Error("an empty build: stayed in cairo.yml")
	}
	contains(t, "serve", e.must(app, "serve"), "runtime v0.18.0: serve")
	if err := os.WriteFile(filepath.Join(app, "composer.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	contains(t, "docker", e.must(app, "docker", "--force"), "Wrote Dockerfile")
	contains(t, "Dockerfile", read(t, filepath.Join(app, "Dockerfile")), "FROM ghcr.io/cairophp/cairo:0.18.0-php8.4@"+fakeDigest+"\n",
		"FROM composer:2@"+fakeDigest+" AS vendor")
}

func TestSkillsOfTheAppsRelease(t *testing.T) {
	e := newEnv(t)
	app := t.TempDir()
	e.must(app, "init", "--cairo", "0.18", "--no-composer")
	out := e.must(app, "skills", "publish", "--laravel")
	contains(t, "skills publish", out, filepath.Join(".agents", "skills", "cairo"), filepath.Join(".claude", "skills", "cairo-laravel"))
	contains(t, "skill", read(t, filepath.Join(app, ".claude", "skills", "cairo-laravel", "SKILL.md")), "cairo-laravel v0.18.0")
	if _, err := os.Stat(filepath.Join(app, ".agents", "skills", "cairo-symfony")); err == nil {
		t.Error("the Symfony skill was published unasked")
	}
	// An upgrade publishes the same skills again, of the new release.
	e.must(app, "upgrade")
	contains(t, "skill", read(t, filepath.Join(app, ".agents", "skills", "cairo", "SKILL.md")), "cairo v0.19.0")
	contains(t, "skill", read(t, filepath.Join(app, ".agents", "skills", "cairo-laravel", "SKILL.md")), "cairo-laravel v0.19.0")
}

func TestWithoutARunningServer(t *testing.T) {
	e := newEnv(t)
	app := t.TempDir()
	e.fails(app, "no cairo.yml here or above", "status")
	e.fails(app, "no runtime installed", "serve", "public/")
	e.must(app, "init", "--cairo", "0.18", "--no-composer")
	// Where no app is, the newest runtime installed serves what it is given.
	elsewhere := t.TempDir()
	contains(t, "serve", e.must(elsewhere, "serve", "public/"), "runtime v0.18.0: serve public/ config= ")
	e.fails(app, "does not answer", "status")
	e.fails(app, "does not answer", "reload")
	out := e.must(app, "doctor")
	contains(t, "doctor", out, "CLI        0.1.0", "Cairo      0.18.0 on PHP 8.5; 0.19.0 is out", "SHA-256 as the lock says", "php.ini    php.ini", "Server     not running")
}

func TestInitForAFramework(t *testing.T) {
	e := newEnv(t)
	app := t.TempDir()
	e.fails(app, "no artisan here", "init", "--laravel", "--no-composer")
	os.WriteFile(filepath.Join(app, "artisan"), []byte("<?php\n"), 0o644)
	out := e.must(app, "init", "--octane", "--no-composer")
	contains(t, "init", out, "composer require cairophp/laravel laravel/octane cairophp/laravel-octane", "cairo php artisan cairo:install", "octane:start --server=cairo")
	if _, err := os.Stat(filepath.Join(app, "server.php")); err == nil {
		t.Error("a Laravel app got the server.php of an app with no framework")
	}
	contains(t, "cairo.yml", read(t, filepath.Join(app, "cairo.yml")), "framework: laravel", "public_dir: public")

	sf := t.TempDir()
	os.MkdirAll(filepath.Join(sf, "public"), 0o755)
	os.WriteFile(filepath.Join(sf, "public", "index.php"), []byte("<?php\n"), 0o644)
	out = e.must(sf, "init", "--symfony", "--no-composer")
	contains(t, "init", out, `composer config extra.runtime.class 'Cairo\Symfony\Runtime'`)
	contains(t, "cairo.yml", read(t, filepath.Join(sf, "cairo.yml")), "entry: public/index.php", "framework: symfony")
}

// A release without an attestation is installed with a word, and refused
// where CAIRO_REQUIRE_ATTESTATION=1 asks for one.
func TestAttestationOfTheRuntime(t *testing.T) {
	e := newEnv(t)
	app := t.TempDir()
	out := e.must(app, "init", "--cairo", "0.18", "--php", "8.4", "--no-composer")
	contains(t, "init", out, "cairo-php8.4-linux-amd64 of cairophp/cairo v0.18.0 has no attestation: checked by its SHA-256 alone")
	e = newEnv(t)
	e.vars = append(e.vars, "CAIRO_REQUIRE_ATTESTATION=1")
	app = t.TempDir()
	contains(t, "init", e.must(app, "init", "--cairo", "0.18", "--php", "8.4", "--no-composer"), "the runtime is not installed yet")
	e.fails(app, "has no attestation, and CAIRO_REQUIRE_ATTESTATION=1 refuses it", "install")
	if _, err := os.Stat(filepath.Join(e.home, "runtimes", "v0.18.0", "php8.4", "cairo-runtime")); err == nil {
		t.Error("a runtime that was refused is in the store")
	}
}
