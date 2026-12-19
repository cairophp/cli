package scaffold

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/cairophp/cairo/config"
	"github.com/cairophp/cairo/phpext"
)

// TestYAMLIsAValidFile reads what init writes with the runtime's own
// reader, with and without the environment that it names.
func TestYAMLIsAValidFile(t *testing.T) {
	envs := []map[string]string{{}, {"CAIRO_THREADS": "4", "CAIRO_LISTEN": ":8080"}}
	for _, framework := range []string{"", "laravel", "symfony"} {
		for _, env := range envs {
			data := YAML(App{Cairo: "0.18", PHP: "8.4", Framework: framework})
			f, err := config.Parse("/app/cairo.yml", data, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
			if err != nil {
				t.Fatalf("framework %q: %v\n%s", framework, err, data)
			}
			if f.Cairo != "0.18" || f.PHP != "8.4" || f.PHPIni != "/app/php.ini" || len(f.HTTP) != 1 {
				t.Errorf("framework %q: %+v", framework, f)
			}
			if listen := f.HTTP[0].Listen; listen != map[bool]string{true: "127.0.0.1:8000", false: ":8080"}[env["CAIRO_LISTEN"] == ""] {
				t.Errorf("listen = %q with %v", listen, env)
			}
		}
	}
	if !strings.Contains(string(YAML(App{Framework: "symfony"})), "entry: public/index.php") {
		t.Error("a Symfony app is not served from public/index.php")
	}
}

func TestDockerfile(t *testing.T) {
	plain := string(Dockerfile(Image{Version: "0.18.0", PHP: "8.4", Base: "ghcr.io/cairophp/cairo:0.18.0-php8.4"}))
	has(t, plain, "FROM ghcr.io/cairophp/cairo:0.18.0-php8.4\n", "COPY --chown=cairo:cairo . /app", `CMD ["serve"]`, "ENV CAIRO_LISTEN=:8080")
	hasNot(t, plain, "composer", "USER root", "runtime", "ENTRYPOINT")

	// A value of cairo.yml reaches each command as one argument of the exec
	// form, which no shell reads.
	built := &Runtime{Builder: "builder", Copy: []string{"cairo.lock", "ext/hello", "go/x"}, APK: []string{"libxslt-dev"},
		Args: []string{"--extensions", "/app/cairo.lock", "--with", "/app/go/x;rm -rf /", "--strict"}}
	full := string(Dockerfile(Image{Version: "0.19.0", PHP: "8.4", Base: "base", Runtime: built, Composer: true, Laravel: true}))
	has(t, full, "FROM composer:2 AS vendor", "FROM builder AS runtime\n"+
		`RUN ["apk","add","--no-cache","libxslt-dev"]`+"\n"+
		`COPY ["cairo.lock","/app/cairo.lock"]`+"\n"+
		`COPY ["ext/hello","/app/ext/hello"]`+"\n"+
		`COPY ["go/x","/app/go/x"]`+"\n"+
		"USER builder\n"+
		`RUN ["cairo-build","fetch","--extensions","/app/cairo.lock","--with","/app/go/x;rm -rf /","--strict"]`+"\n"+
		`RUN --network=none ["cairo-build","--extensions","/app/cairo.lock","--with","/app/go/x;rm -rf /","--strict","-o","/work/out/cairo"]`+"\n",
		"FROM base\nCOPY --from=runtime /work/out/cairo /usr/local/bin/cairo\nCOPY --from=vendor --chown=cairo:cairo /app /app\n",
		`RUN ["php","artisan","package:discover","--ansi"]`)
	hasNot(t, full, "COPY . /app", "ENTRYPOINT")

	// A builder in one step sees the app and runs as root, as it did.
	old := string(Dockerfile(Image{Version: "0.18.0", PHP: "8.4", Base: "base", Runtime: &Runtime{Builder: "builder", Legacy: true, Args: []string{"--with", "/app/go/x"}}}))
	has(t, old, "FROM builder AS runtime\nCOPY . /app\n"+`RUN ["/src/scripts/cairo-build","--with","/app/go/x","-o","/out/cairo"]`,
		"COPY --from=runtime /out/cairo /usr/local/bin/cairo")
	hasNot(t, old, "USER builder", "--network")
}

func TestScratch(t *testing.T) {
	img := Image{Version: "0.19.0", PHP: "8.4", Base: "base", Scratch: true, Composer: true}
	plain := string(Dockerfile(img))
	has(t, plain, "FROM base AS rootfs\nUSER root\nRUN mkdir -p /rootfs", "cp /etc/ssl/certs/ca-certificates.crt /rootfs/etc/ssl/certs/",
		"cp /usr/local/bin/cairo /rootfs/usr/local/bin/", "chown 1000:1000 /rootfs/app",
		"FROM scratch\nCOPY --from=rootfs /rootfs/ /\nENV PATH=/usr/local/bin\nCOPY --from=vendor --chown=1000:1000 /app /app\nWORKDIR /app\nUSER 1000:1000\n",
		`ENTRYPOINT ["cairo"]`+"\n"+`CMD ["serve"]`)
	hasNot(t, plain, "cairo:cairo", "AS runtime", "--from=runtime")
	img.Runtime = &Runtime{Builder: "builder", Copy: []string{"cairo.lock"}, Args: []string{"--extensions", "/app/cairo.lock"}}
	has(t, string(Dockerfile(img)), "FROM base AS rootfs\nUSER root\nCOPY --from=runtime /work/out/cairo /usr/local/bin/cairo\nRUN mkdir")
}

func TestBuildDockerfile(t *testing.T) {
	r := &Runtime{Builder: "builder", Copy: []string{"cairo.lock"}, Args: []string{"--extensions", "/app/cairo.lock"}}
	out := string(BuildDockerfile(Image{Version: "0.19.0", PHP: "8.4", Runtime: r}))
	has(t, out, "FROM builder AS runtime\n", "USER builder\n", "\nFROM scratch\nCOPY --from=runtime /work/out/cairo /cairo-runtime\n")
	hasNot(t, out, "/app/.", "COPY . ")
}

func TestDebian(t *testing.T) {
	pins := []phpext.Extension{{Name: "intl"}, {Name: "gd"}, {Name: "redis", PIE: "phpredis/phpredis", Options: []string{"--enable-redis-zstd"}},
		{Name: "Imagick", PECL: "imagick-3.8.0"}, {Name: "hello", Path: "ext/hello", Options: []string{"--enable-hello"}}}
	dev := string(DevDockerfile(Image{Version: "0.19.0", PHP: "8.4", Base: "native", Debian: DebianFor(pins, true)}))
	has(t, dev, "FROM native AS debian-libs\nUSER root\n"+
		`RUN ["sh","-c","apt-get update && apt-get install -y --no-install-recommends \"$@\" && rm -rf /var/lib/apt/lists/*","apt-get","libfreetype-dev","libicu-dev","libjpeg62-turbo-dev","libmagickwand-dev","libpng-dev","libwebp-dev"]`,
		"FROM debian-libs AS extensions\nUSER root\n"+
			`COPY ["cairo.lock","/ext/cairo.lock"]`+"\n"+
			`COPY ["ext/hello","/ext/ext/hello"]`+"\n"+
			`RUN ["docker-php-source","extract"]`+"\n"+
			"# The sources that cairo.lock pins, each fetched and checked against its pin.\n"+
			`RUN ["cairo-ext","sources","-lock","/ext/cairo.lock","-into","/usr/src/php/ext","-strict"]`+"\n"+
			`RUN --network=none ["docker-php-ext-configure","gd","--with-freetype","--with-jpeg","--with-webp"]`+"\n"+
			`RUN --network=none ["docker-php-ext-configure","redis","--enable-redis-zstd"]`+"\n"+
			`RUN --network=none ["docker-php-ext-configure","hello","--enable-hello"]`+"\n"+
			`RUN --network=none ["sh","-c","docker-php-ext-install -j\"$(nproc)\" \"$@\"","docker-php-ext-install","intl","gd","redis","imagick","hello"]`,
		"\nFROM debian-libs\nCOPY --from=extensions /usr/local/lib/php/extensions/ /usr/local/lib/php/extensions/\n"+
			"COPY --from=extensions /usr/local/etc/php/conf.d/ /usr/local/etc/php/conf.d/\nUSER cairo\n")
	hasNot(t, dev, "pecl install")

	// PHP's own alone need neither cairo-ext nor the lock.
	prod := string(Dockerfile(Image{Version: "0.19.0", PHP: "8.4", Base: "native", Debian: DebianFor(pins[1:2], false)}))
	has(t, prod, "FROM native AS debian-libs", "FROM debian-libs AS extensions", "\nFROM debian-libs\nCOPY --from=extensions",
		"USER cairo\nCOPY --chown=cairo:cairo . /app")
	hasNot(t, prod, `"cairo-ext"`, `"cairo.lock"`)

	// No extension: the Debian image as it is.
	none := string(Dockerfile(Image{Version: "0.19.0", PHP: "8.4", Base: "native", Debian: DebianFor(nil, false)}))
	has(t, none, "\nFROM native\nCOPY --chown=cairo:cairo . /app")
	hasNot(t, none, "extensions", "USER root")
}

// Every exec form is a JSON list of strings, as Docker reads it.
func TestExecFormIsJSON(t *testing.T) {
	line := execForm("RUN --network=none", "a\"b", []string{"$(x)", "<&>"}, "\n")
	var list []string
	if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "RUN --network=none ")), &list); err != nil {
		t.Fatalf("%s: %v", line, err)
	}
	if !slices.Equal(list, []string{"a\"b", "$(x)", "<&>", "\n"}) || strings.Contains(line, "\\u003c") {
		t.Errorf("%s: %q", line, list)
	}
}

func has(t *testing.T, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("lacks %q:\n%s", want, text)
		}
	}
}

func hasNot(t *testing.T, text string, unwanted ...string) {
	t.Helper()
	for _, u := range unwanted {
		if strings.Contains(text, u) {
			t.Errorf("has %q:\n%s", u, text)
		}
	}
}
