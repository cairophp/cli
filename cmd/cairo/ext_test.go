package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cairophp/cli/internal/archivetest"
)

const redisCommit = "6363636363636363636363636363636363636363"

// sources serves what the tests pin: APCu on PECL, phpredis on Packagist
// with its archive on GitHub, and no advisory.
func (e *env) sources() {
	e.gh.serves("/rest/r/apcu/stable.txt", []byte("5.1.28\n"))
	e.gh.serves("/get/apcu-5.1.28.tgz", archivetest.TarGz(map[string]string{
		"package.xml":           "<package><providesextension>apcu</providesextension></package>",
		"apcu-5.1.28/config.m4": "PHP_ARG_ENABLE(apcu)\nPHP_NEW_EXTENSION(apcu, apc.c, $ext_shared)\n",
	}))
	e.newRedis("6.3.0", redisCommit)
	e.gh.serves("/api/security-advisories/", []byte(`{"advisories":{}}`))
}

// newRedis has Packagist list version of phpredis, newer than the others.
func (e *env) newRedis(version, commit string) {
	redis := map[string]any{
		"name": "phpredis/phpredis", "version": version, "type": "php-ext",
		"php-ext": map[string]any{"extension-name": "redis", "configure-options": []map[string]any{{"name": "enable-redis-zstd"}}},
		"dist":    map[string]string{"type": "zip", "url": "https://api.github.com/repos/phpredis/phpredis/zipball/" + commit, "reference": commit},
		"source":  map[string]string{"type": "git", "url": "https://github.com/phpredis/phpredis.git", "reference": commit},
	}
	body, _ := json.Marshal(map[string]any{"packages": map[string]any{"phpredis/phpredis": []any{redis}}, "minified": "composer/2.0"})
	e.gh.serves("/p2/phpredis/phpredis.json", body)
	e.gh.serves("/repos/phpredis/phpredis/zipball/"+commit, archivetest.Zip(map[string]string{
		"phpredis-phpredis-" + commit[:4] + "/config.m4": "PHP_ARG_ENABLE([redis-zstd], [zstd], [--enable-redis-zstd])\nPHP_NEW_EXTENSION(redis, redis.c, $ext_shared)\n",
		"phpredis-phpredis-" + commit[:4] + "/redis.c":   "/* redis " + version + " */\n",
	}))
}

// fakeDocker puts a docker first on the PATH of the CLI that notes how it
// was run, keeps the Dockerfile and the context of the last build, and
// outputs a runtime where a build asks for one. It returns where it keeps
// them.
func (e *env) fakeDocker() string {
	bin, log := e.t.TempDir(), e.t.TempDir()
	script := `#!/bin/sh
log='` + log + `'
echo "$*" >> "$log/runs"
case "$1" in
build)
  shift
  out=
  while [ $# -gt 0 ]; do
    case "$1" in
      --file) cp "$2" "$log/Dockerfile"; shift 2 ;;
      --output) out="${2#type=local,dest=}"; shift 2 ;;
      --tag) shift 2 ;;
      --) rm -rf "$log/context"; cp -R "$2" "$log/context"; shift 2 ;;
      *) echo "fake docker: $1?" >&2; exit 2 ;;
    esac
  done
  if [ -n "$out" ]; then
    cp "$log/built-runtime" "$out/cairo-runtime"
  fi ;;
run)
  printf '[PHP Modules]\nCore\nctype\nintl\n' ;;
esac
`
	built := `#!/bin/sh
if [ "$1" = php ] && [ "$2" = -m ]; then
  printf '[PHP Modules]\nCore\napcu\nctype\nhello\nintl\nredis\n'
  exit 0
fi
echo "the built runtime: $*"
`
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(log, "built-runtime"), []byte(built), 0o755); err != nil {
		e.t.Fatal(err)
	}
	e.vars = append(e.vars, "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

func write(t *testing.T, dir, name, text string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// listing is every file under dir, relative, with slashes.
func listing(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(dir, path)
			out = append(out, filepath.ToSlash(rel))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(out)
	return out
}

// An app's extensions are pinned as they are added, and built from the
// pins alone: into Cairo's static binary by default, in the Debian image
// with --debian, and into the image that cairo docker writes.
func TestExtensions(t *testing.T) {
	e := newEnv(t)
	e.sources()
	docker := e.fakeDocker()
	app := t.TempDir()
	e.must(app, "init", "--cairo", "0.20", "--php", "8.4", "--no-composer")
	write(t, app, "ext/hello/config.m4", "PHP_ARG_ENABLE([hello], [hello])\nPHP_NEW_EXTENSION(hello, hello.c, $ext_shared)\n")
	write(t, app, "ext/hello/hello.c", "/* hello */\n")
	write(t, app, "ext/hello/.env", "SECRET=1\n")
	write(t, app, ".env", "SECRET=1\n")

	contains(t, "ext add", e.must(app, "ext", "add", "ctype"), "has it already")
	e.fails(app, "cairo ext add --pecl redis", "ext", "add", "redis")
	e.fails(app, "is not a PECL package", "ext", "add", "--pecl", "redis;rm")
	contains(t, "ext add", e.must(app, "ext", "add", "intl", "gd"), "Pinned intl: PHP's own", "Pinned gd: PHP's own", "Run cairo build")
	contains(t, "ext add", e.must(app, "ext", "add", "--pecl", "apcu"), "Pinned apcu: PECL apcu-5.1.28, archive sha256 ")
	contains(t, "ext add", e.must(app, "ext", "add", "--pie", "phpredis/phpredis", "--option", "--enable-redis-zstd"),
		"Pinned redis: phpredis/phpredis 6.3.0, https://github.com/phpredis/phpredis commit "+redisCommit+", files h1:")
	contains(t, "ext add", e.must(app, "ext", "add", "--folder", "ext/hello"), "Pinned hello: the folder ext/hello")
	contains(t, "cairo.yml", read(t, filepath.Join(app, "cairo.yml")), "extensions:\n    - intl\n    - gd\n", "pecl:\n    - apcu\n",
		"- package: phpredis/phpredis\n      options: [--enable-redis-zstd]\n", "- path: ext/hello\n")
	contains(t, "cairo.lock", read(t, filepath.Join(app, "cairo.lock")), `"name": "intl"`, `"pecl": "apcu-5.1.28"`,
		`"pie": "phpredis/phpredis"`, `"commit": "`+redisCommit+`"`, `"path": "ext/hello"`)
	contains(t, "ext list", e.must(app, "ext", "list"), "redis: phpredis/phpredis 6.3.0", "hello: the folder ext/hello")

	// Cairo's static binary, by default: the builder sees the pins and the
	// folder, nothing else of the app.
	e.fails(app, "run cairo build", "serve")
	contains(t, "build", e.must(app, "build"), "Built .cairo/bin/cairo-runtime")
	contains(t, "the build's Dockerfile", read(t, filepath.Join(docker, "Dockerfile")),
		"FROM ghcr.io/cairophp/cairo-builder:0.20.0-php8.4@"+fakeDigest+" AS runtime\n"+
			`COPY ["cairo.lock","/app/cairo.lock"]`+"\n"+`COPY ["ext/hello","/app/ext/hello"]`+"\nUSER builder\n"+
			`RUN ["cairo-build","fetch","--extensions","/app/cairo.lock"]`+"\n"+
			`RUN --network=none ["cairo-build","--extensions","/app/cairo.lock","-o","/work/out/cairo"]`+"\n",
		"FROM scratch\nCOPY --from=runtime /work/out/cairo /cairo-runtime\n")
	if got := listing(t, filepath.Join(docker, "context")); !slices.Equal(got, []string{"cairo.lock", "ext/hello/config.m4", "ext/hello/hello.c"}) {
		t.Errorf("the build's context: %v", got)
	}
	pins := read(t, filepath.Join(docker, "context", "cairo.lock"))
	if contains(t, "the build's cairo.lock", pins, `"pie": "phpredis/phpredis"`); strings.Contains(pins, `"assets"`) {
		t.Errorf("the build's cairo.lock has more than the pins:\n%s", pins)
	}
	contains(t, "serve", e.must(app, "serve"), "the built runtime: serve")

	// composer.json's extensions against the runtime.
	write(t, app, "composer.json", `{"require":{"php":">=8.4","ext-apcu":"*","ext-intl":"*","ext-mongodb":"^2.1"}}`)
	out, ok := e.run(app, "ext", "check")
	if ok || !strings.Contains(out, "mongodb: cairo ext add --pecl mongodb") || strings.Contains(out, "apcu:") {
		t.Errorf("ext check (ok %v):\n%s", ok, out)
	}
	os.Remove(filepath.Join(app, "composer.json"))

	// A new release of a PIE package is pinned by cairo ext update, and the
	// runtime is built again.
	contains(t, "ext update", e.must(app, "ext", "update", "phpredis/phpredis"), "Unchanged redis: phpredis/phpredis 6.3.0")
	e.newRedis("6.3.1", "6313131313131313131313131313131313131313")
	contains(t, "ext update", e.must(app, "ext", "update", "redis"), "Updated redis: phpredis/phpredis 6.3.1", "was redis: phpredis/phpredis 6.3.0")
	e.fails(app, "run cairo build", "serve")
	e.must(app, "build", "--strict")
	contains(t, "the build's Dockerfile", read(t, filepath.Join(docker, "Dockerfile")),
		`RUN ["cairo-build","fetch","--extensions","/app/cairo.lock","--strict"]`)

	// The Debian image builds the same pins.
	contains(t, "build --debian", e.must(app, "build", "--debian"), "Built cairo-app-")
	contains(t, "the Debian Dockerfile", read(t, filepath.Join(docker, "Dockerfile")),
		"FROM ghcr.io/cairophp/cairo:0.20.0-php8.4-trixie@"+fakeDigest+" AS debian-libs\n", "libicu-dev",
		`RUN ["cairo-ext","sources","-lock","/ext/cairo.lock","-into","/usr/src/php/ext"]`,
		`RUN --network=none ["docker-php-ext-configure","redis","--enable-redis-zstd"]`,
		`"docker-php-ext-install","intl","gd","apcu","redis","hello"]`)
	contains(t, "build.json", read(t, filepath.Join(app, ".cairo", "build.json")), `"kind": "image"`)

	// The image of the app.
	contains(t, "docker", e.must(app, "docker"), "Wrote Dockerfile")
	contains(t, "Dockerfile", read(t, filepath.Join(app, "Dockerfile")), "AS runtime\n", `COPY ["ext/hello","/app/ext/hello"]`,
		"FROM ghcr.io/cairophp/cairo:0.20.0-php8.4@"+fakeDigest+"\nCOPY --from=runtime /work/out/cairo /usr/local/bin/cairo\n")
	e.must(app, "docker", "--force", "--scratch")
	contains(t, "Dockerfile", read(t, filepath.Join(app, "Dockerfile")), "FROM scratch\nCOPY --from=rootfs /rootfs/ /\n", `ENTRYPOINT ["cairo"]`)
	e.must(app, "docker", "--force", "--debian")
	contains(t, "Dockerfile", read(t, filepath.Join(app, "Dockerfile")), "-trixie@"+fakeDigest+" AS debian-libs", "\nFROM debian-libs\n")
	e.fails(app, "--debian and --scratch", "docker", "--force", "--debian", "--scratch")

	// A pin is what cairo.yml asks for, or no build is made.
	yml := filepath.Join(app, "cairo.yml")
	before := read(t, yml)
	os.WriteFile(yml, []byte(strings.Replace(before, "- package: phpredis/phpredis\n", "- package: phpredis/phpredis\n      version: ^7.0\n", 1)), 0o644)
	e.fails(app, "build.pie[0] (phpredis/phpredis) has no pin in cairo.lock", "build")
	os.WriteFile(yml, []byte(before), 0o644)

	contains(t, "ext remove", e.must(app, "ext", "remove", "intl", "gd", "apcu", "phpredis/phpredis", "ext/hello"), "Removed")
	if strings.Contains(read(t, yml), "build:") || strings.Contains(read(t, filepath.Join(app, "cairo.lock")), "extensions") {
		t.Error("build: or its pins stayed")
	}
	contains(t, "serve", e.must(app, "serve"), "runtime v0.20.0: serve")
}

// The builder of an older release builds no extension, and runs as it
// did for native functions.
func TestOlderBuilder(t *testing.T) {
	e := newEnv(t)
	e.sources()
	docker := e.fakeDocker()
	e.gh.labelled("cairophp/cairo-builder", nil)
	app := t.TempDir()
	e.must(app, "init", "--cairo", "0.20", "--php", "8.4", "--no-composer")
	e.must(app, "ext", "add", "--pecl", "apcu")
	e.fails(app, "the builder of Cairo 0.20.0 builds no PHP extension", "build")
	e.must(app, "build", "--debian")
	e.must(app, "ext", "remove", "apcu")

	write(t, app, "go/billing/go.mod", "module example.com/billing\n")
	yml := filepath.Join(app, "cairo.yml")
	os.WriteFile(yml, []byte(read(t, yml)+"build:\n  go: [./go/billing]\n"), 0o644)
	e.must(app, "build")
	runs := read(t, filepath.Join(docker, "runs"))
	contains(t, "docker", runs, app+":/app:ro", "--with /app/go/billing -o /app/.cairo/bin/cairo-runtime")
	e.fails(app, "the Debian image cannot have them", "build", "--debian")
}

// The pins stay in cairo.lock when the app moves to another release or
// another PHP, which cairo ext update pins them for.
func TestPinsOutliveTheRelease(t *testing.T) {
	e := newEnv(t)
	e.sources()
	app := t.TempDir()
	e.must(app, "init", "--cairo", "0.19", "--php", "8.4", "--no-composer")
	e.must(app, "ext", "add", "--pecl", "apcu")
	lockFile := filepath.Join(app, "cairo.lock")
	contains(t, "upgrade", e.must(app, "upgrade"), "Cairo 0.20.0, PHP 8.4")
	contains(t, "cairo.lock", read(t, lockFile), `"cairo": "v0.20.0"`, `"pecl": "apcu-5.1.28"`)
	yml := filepath.Join(app, "cairo.yml")
	os.WriteFile(yml, []byte(strings.Replace(read(t, yml), `php: "8.4"`, `php: "8.5"`, 1)), 0o644)
	contains(t, "install", e.must(app, "install"), "pinned for PHP 8.4: cairo ext update pins them for PHP 8.5")
	contains(t, "cairo.lock", read(t, lockFile), `"php": "8.5"`, `"pecl": "apcu-5.1.28"`)
}

// An app whose cairo.yml names extensions and that has no cairo.lock yet
// (a checkout before its first cairo install): ext remove takes them out
// of cairo.yml and writes no lock.
func TestExtRemoveWithoutALock(t *testing.T) {
	e := newEnv(t)
	app := t.TempDir()
	e.must(app, "init", "--cairo", "0.20", "--php", "8.4", "--no-composer")
	lockFile := filepath.Join(app, "cairo.lock")
	os.Remove(lockFile)
	yml := filepath.Join(app, "cairo.yml")
	os.WriteFile(yml, []byte(read(t, yml)+"build:\n  extensions: [intl, gd]\n"), 0o644)

	e.fails(app, "cairo.yml's build: has no extension apcu", "ext", "remove", "apcu")
	contains(t, "ext remove", e.must(app, "ext", "remove", "intl"), "Removed intl from cairo.yml")
	if got := read(t, yml); strings.Contains(got, "intl") || !strings.Contains(got, "gd") {
		t.Errorf("cairo.yml after ext remove intl:\n%s", got)
	}
	if _, err := os.Stat(lockFile); err == nil {
		t.Error("ext remove wrote a cairo.lock for an app that had none")
	}
}

// Packagist's advisories of a pinned package: the one that takes the
// pinned version, the one whose versions cannot be read, which may, and
// not the one of other versions.
func TestAdvisoriesOfThePins(t *testing.T) {
	e := newEnv(t)
	e.sources()
	e.gh.serves("/api/security-advisories/", []byte(`{"advisories":{"phpredis/phpredis":[
		{"advisoryId":"PKSA-1","title":"takes the pin","affectedVersions":">=6.0,<6.4","severity":"high","link":"https://example.test/1"},
		{"advisoryId":"PKSA-2","title":"in a form of its own","affectedVersions":"six point something","link":"https://example.test/2"},
		{"advisoryId":"PKSA-3","title":"of older versions","affectedVersions":"<5.0","link":"https://example.test/3"}]}}`))
	app := t.TempDir()
	e.must(app, "init", "--cairo", "0.20", "--php", "8.4", "--no-composer")
	for _, args := range [][]string{{"ext", "add", "--pie", "phpredis/phpredis"}, {"ext", "update", "redis"}} {
		out := e.must(app, args...)
		contains(t, strings.Join(args, " "), out,
			"phpredis/phpredis 6.3.0: takes the pin (high, PKSA-1) https://example.test/1",
			`Advisory PKSA-2 of phpredis/phpredis names its versions as "six point something", which cannot be read here: it may apply`)
		if strings.Contains(out, "PKSA-3") {
			t.Errorf("%v names an advisory of other versions:\n%s", args, out)
		}
	}
}

// The Debian build compares the image's extensions with those of the
// release's image only once that image was checked as the runtime's is:
// one that is not the release's is never run.
func TestTheDebianBuildRunsNoImageUnchecked(t *testing.T) {
	e := newEnv(t)
	e.vars = append(e.vars, "CAIRO_REQUIRE_ATTESTATION=") // as it is for a user
	docker := e.fakeDocker()
	app := t.TempDir()
	write(t, app, "cairo.yml", "cairo: \"0.18\"\nphp: \"8.4\"\napp:\n  entry: cairo.php\nbuild:\n  extensions: [intl]\n")
	write(t, app, "cairo.php", "<?php echo 'hi';\n")
	sum := strings.Repeat("a", 64)
	lock := func(image string) {
		write(t, app, "cairo.lock", `{"cairo": "v0.18.0", "php": "8.4",
 "assets": {"linux-amd64": {"name": "cairo-php8.4-linux-amd64", "sha256": "`+sum+`"}, "linux-arm64": {"name": "cairo-php8.4-linux-arm64", "sha256": "`+sum+`"}},
 "image": "`+image+`",
 "images": {"native": "ghcr.io/cairophp/cairo:0.18.0-php8.4-trixie@sha256:be1701e4bc05f83e8d392236bd03296ef512a559bd3314ce67a861845e4a521b"},
 "extensions": [{"name": "intl"}]}`)
	}
	runs := func() string { return read(t, filepath.Join(docker, "runs")) }

	other := "ghcr.io/cairophp/cairo:0.18.0-php8.4@sha256:" + strings.Repeat("e", 64)
	lock(other)
	contains(t, "build --debian", e.must(app, "build", "--debian"), "Built cairo-app-",
		"The image's extensions are not compared with those of Cairo's binary: "+other+" is not the image")
	if strings.Contains(runs(), strings.Repeat("e", 64)) {
		t.Errorf("docker ran the image that is not the release's:\n%s", runs())
	}

	pinned := "ghcr.io/cairophp/cairo:0.18.0-php8.4@sha256:237119e38368fea972a4a4d53458999e0b0ad809fca75c4ce14457f2c2f65980"
	lock("ghcr.io/cairophp/cairo:0.18.0-php8.4")
	e.must(app, "build", "--debian")
	if !strings.Contains(runs(), "run --rm -- "+pinned+" php -m") {
		t.Errorf("docker did not compare with the release's image by its pinned digest:\n%s", runs())
	}
}
