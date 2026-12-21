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
		"CAIRO_PACKAGIST_URL="+e.gh.URL, "CAIRO_PECL_URL="+e.gh.URL,
		"CAIRO_RUNTIME=", "CAIRO_CONFIG=", "CAIRO_BINARY=", "GITHUB_TOKEN=", "XDG_RUNTIME_DIR="+t.TempDir(),
		// The releases of the tests are no workflow's, so none is attested:
		// they are taken by their sums (TestAttestationOfTheRuntime sets it).
		"CAIRO_REQUIRE_ATTESTATION=0")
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
	out := e.must(app, "init", "--cairo", "0.19", "--php", "8.4", "--no-composer")
	contains(t, "init", out, "Wrote cairo.yml", "Wrote php.ini", "Wrote server.php", "Cairo 0.19.0, PHP 8.4", "cairo serve")
	contains(t, "cairo.yml", read(t, filepath.Join(app, "cairo.yml")), `cairo: "0.19"`, `php: "8.4"`, "php_ini: php.ini", "entry: server.php")
	contains(t, "php.ini", read(t, filepath.Join(app, "php.ini")), "opcache.validate_timestamps = 0", "expose_php = Off")
	runtimePath := filepath.Join(e.home, "runtimes", "v0.19.0", "php8.4", "cairo-runtime")
	if _, err := os.Stat(runtimePath); err != nil {
		t.Fatalf("the runtime is not installed: %v", err)
	}
	e.fails(app, "cairo.yml is here already", "init", "--no-composer")

	sub := filepath.Join(app, "public")
	os.Mkdir(sub, 0o755)
	out = e.must(sub, "serve", "--watch")
	contains(t, "serve", out, "runtime v0.19.0: serve --watch config="+filepath.Join(app, "cairo.yml"), "binary="+runtimePath,
		"found="+filepath.Join(app, "cairo.yml"))
	// The file the CLI checked is the one marked, whatever the environment had.
	vars := e.vars
	e.vars = append(e.vars, "CAIRO_CONFIG_FOUND=/elsewhere/cairo.yml")
	if out := e.must(sub, "serve"); strings.Contains(out, "/elsewhere") || !strings.Contains(out, "found="+filepath.Join(app, "cairo.yml")) {
		t.Errorf("serve with another CAIRO_CONFIG_FOUND in the environment:\n%s", out)
	}
	e.vars = vars
	contains(t, "php", e.must(app, "php", "-r", "echo 1;"), "runtime v0.19.0: php -r echo 1;")

	out = e.must(app, "upgrade")
	contains(t, "upgrade", out, "Cairo 0.20.0, PHP 8.4", "releases/tag/v0.20.0")
	contains(t, "cairo.yml", read(t, filepath.Join(app, "cairo.yml")), `cairo: "0.20"`, "# The Cairo release")
	contains(t, "cairo.lock", read(t, filepath.Join(app, "cairo.lock")), `"cairo": "v0.20.0"`, "cairo-php8.4-linux-amd64", `"image": "ghcr.io/cairophp/cairo:0.20.0-php8.4@`+fakeDigest+`"`,
		`"native": "ghcr.io/cairophp/cairo:0.20.0-php8.4-trixie@`+fakeDigest+`"`,
		`"builder-rust": "ghcr.io/cairophp/cairo-builder:0.20.0-php8.4-rust@`+fakeDigest+`"`)
	contains(t, "serve", e.must(app, "serve"), "runtime v0.20.0: serve")
	contains(t, "upgrade", e.must(app, "upgrade"), "on Cairo 0.20.0 already")
	contains(t, "version", e.must(app, "version"), "cairo CLI 0.1.0", "Cairo 0.20.0, PHP 8.4")
}

func TestTheLockFollowsTheFile(t *testing.T) {
	e := newEnv(t)
	app := t.TempDir()
	e.must(app, "init", "--cairo", "0.19.0", "--no-composer")
	yml := filepath.Join(app, "cairo.yml")
	contains(t, "cairo.yml", read(t, yml), `cairo: "0.19.0"`, `php: "8.5"`)
	os.WriteFile(yml, []byte(strings.Replace(read(t, yml), `cairo: "0.19.0"`, `cairo: "0.20"`, 1)), 0o644)
	contains(t, "install", e.must(app, "install"), "Locked Cairo 0.20.0 for PHP 8.5", "cairo-runtime")

	// A runtime that is not the file the lock names is not run.
	path := filepath.Join(e.home, "runtimes", "v0.20.0", "php8.5", "cairo-runtime")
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

func TestSkillsOfTheAppsRelease(t *testing.T) {
	e := newEnv(t)
	app := t.TempDir()
	e.must(app, "init", "--cairo", "0.19", "--no-composer")
	out := e.must(app, "skills", "publish", "--laravel")
	contains(t, "skills publish", out, filepath.Join(".agents", "skills", "cairo"), filepath.Join(".claude", "skills", "cairo-laravel"))
	contains(t, "skill", read(t, filepath.Join(app, ".claude", "skills", "cairo-laravel", "SKILL.md")), "cairo-laravel v0.19.0")
	if _, err := os.Stat(filepath.Join(app, ".agents", "skills", "cairo-symfony")); err == nil {
		t.Error("the Symfony skill was published unasked")
	}
	// An upgrade publishes the same skills again, of the new release.
	e.must(app, "upgrade")
	contains(t, "skill", read(t, filepath.Join(app, ".agents", "skills", "cairo", "SKILL.md")), "cairo v0.20.0")
	contains(t, "skill", read(t, filepath.Join(app, ".agents", "skills", "cairo-laravel", "SKILL.md")), "cairo-laravel v0.20.0")
}

func TestWithoutARunningServer(t *testing.T) {
	e := newEnv(t)
	app := t.TempDir()
	e.fails(app, "no cairo.yml here or above", "status")
	e.fails(app, "no runtime installed", "serve", "public/")
	e.must(app, "init", "--cairo", "0.19", "--no-composer")
	// Where no app is, the newest runtime installed serves what it is given.
	elsewhere := t.TempDir()
	contains(t, "serve", e.must(elsewhere, "serve", "public/"), "runtime v0.19.0: serve public/ config= ")
	e.fails(app, "does not answer", "status")
	e.fails(app, "does not answer", "reload")
	out := e.must(app, "doctor")
	contains(t, "doctor", out, "CLI        0.1.0", "Cairo      0.19.0 on PHP 8.5; 0.20.0 is out", "SHA-256 as the lock says", "php.ini    php.ini", "Server     not running")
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

// A release after the last one from before attestations that shows none
// is refused, as is any release where CAIRO_REQUIRE_ATTESTATION=1 asks for
// one, and CAIRO_REQUIRE_ATTESTATION=0 takes it by its sums. A release from
// before attestations is taken only with the SHA256SUMS it was published
// with, whatever the setting, and one older than the CLI runs not at all.
func TestAttestationOfTheRuntime(t *testing.T) {
	for _, c := range []struct{ cairo, setting, refused string }{
		{"0.20", "", "has no attestation: not used. Every release after 0.18.0 is attested"},
		{"0.20", "1", "has no attestation, and CAIRO_REQUIRE_ATTESTATION=1 refuses it"},
		{"0.20", "0", ""},
		{"0.18", "", "the SHA256SUMS of cairophp/cairo v0.18.0 is not the one it was released with"},
		{"0.18", "0", "the SHA256SUMS of cairophp/cairo v0.18.0 is not the one it was released with"},
	} {
		e := newEnv(t)
		e.vars = append(e.vars, "CAIRO_REQUIRE_ATTESTATION="+c.setting)
		app := t.TempDir()
		out := e.must(app, "init", "--cairo", c.cairo, "--php", "8.4", "--no-composer")
		runtime := filepath.Join(e.home, "runtimes", "v"+c.cairo+".0", "php8.4", "cairo-runtime")
		if c.refused == "" {
			contains(t, "init", out, "cairo-php8.4-linux-amd64 of cairophp/cairo v"+c.cairo+".0 has no attestation: checked by its SHA-256 alone")
			if info, err := os.Stat(runtime); err != nil || info.Mode().Perm() != 0o755 {
				t.Errorf("Cairo %s, setting %q: the runtime in the store: %v", c.cairo, c.setting, err)
			}
			continue
		}
		contains(t, "init", out, "the runtime is not installed yet")
		e.fails(app, c.refused, "install")
		if left, _ := filepath.Glob(filepath.Join(filepath.Dir(runtime), "*")); len(left) != 0 {
			t.Errorf("Cairo %s, setting %q: a runtime that was refused left %v in the store", c.cairo, c.setting, left)
		}
	}
	e := newEnv(t)
	e.fails(t.TempDir(), "Cairo 0.17.0 cannot read cairo.yml: the CLI runs Cairo 0.18.0 and later", "init", "--cairo", "0.17", "--php", "8.4", "--no-composer")
}

// A lock of 0.18.0 that names its image by its tag alone runs the image by
// the digest it was published with: in Docker, and in the Dockerfile that
// cairo docker writes. The lock itself stays as it was.
func TestALockOf018ByTagRunsItsPinnedImage(t *testing.T) {
	e := newEnv(t)
	docker := e.fakeDocker()
	e.vars = append(e.vars, "CAIRO_RUNTIME=docker")
	app := t.TempDir()
	write(t, app, "cairo.yml", "cairo: \"0.18\"\nphp: \"8.4\"\napp:\n  entry: server.php\n")
	write(t, app, "server.php", "<?php\n")
	lock := `{
  "cairo": "v0.18.0",
  "php": "8.4",
  "assets": {
    "linux-amd64": {"name": "cairo-php8.4-linux-amd64", "sha256": "` + strings.Repeat("a", 64) + `"},
    "linux-arm64": {"name": "cairo-php8.4-linux-arm64", "sha256": "` + strings.Repeat("b", 64) + `"}
  },
  "image": "ghcr.io/cairophp/cairo:0.18.0-php8.4"
}
`
	write(t, app, "cairo.lock", lock)
	const pinned = "ghcr.io/cairophp/cairo:0.18.0-php8.4@sha256:237119e38368fea972a4a4d53458999e0b0ad809fca75c4ce14457f2c2f65980"
	e.must(app, "serve")
	contains(t, "docker run", read(t, filepath.Join(docker, "runs")), pinned)
	if strings.Contains(read(t, filepath.Join(docker, "runs")), "CAIRO_CONFIG_FOUND") {
		t.Error("Docker mode marks cairo.yml as found: the container's file is the mounted folder's")
	}
	e.must(app, "docker")
	contains(t, "Dockerfile", read(t, filepath.Join(app, "Dockerfile")), "FROM "+pinned)
	if got := read(t, filepath.Join(app, "cairo.lock")); got != lock {
		t.Errorf("the lock was written:\n%s", got)
	}
}
