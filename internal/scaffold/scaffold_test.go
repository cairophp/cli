package scaffold

import (
	"strings"
	"testing"

	"github.com/cairophp/cairo/config"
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
	for _, want := range []string{"FROM ghcr.io/cairophp/cairo:0.18.0-php8.4\n", "COPY --chown=cairo:cairo . /app", `CMD ["serve"]`, "ENV CAIRO_LISTEN=:8080"} {
		if !strings.Contains(plain, want) {
			t.Errorf("plain Dockerfile lacks %q:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "composer") || strings.Contains(plain, "USER root") {
		t.Errorf("plain Dockerfile has what it does not need:\n%s", plain)
	}
	full := string(Dockerfile(Image{
		Version: "0.18.0", PHP: "8.4", Base: "base", Builder: "builder", Build: []string{"--with", "/app/go/x;rm -rf /"},
		Composer: true, Laravel: true,
	}))
	for _, want := range []string{"FROM composer:2 AS vendor", "FROM builder AS runtime",
		`RUN ["/src/scripts/cairo-build","--with","/app/go/x;rm -rf /","-o","/out/cairo"]`,
		"COPY --from=runtime /out/cairo /usr/local/bin/cairo", "COPY --from=vendor --chown=cairo:cairo /app /app", "php artisan package:discover"} {
		if !strings.Contains(full, want) {
			t.Errorf("Dockerfile lacks %q:\n%s", want, full)
		}
	}
}

func TestExtensions(t *testing.T) {
	dev := string(DevDockerfile(Image{Version: "0.18.0", PHP: "8.4", Base: "native", Extensions: []string{"intl", "gd", "bcmath"}, PECL: []string{"redis-6.1.0", "imagick"}}))
	for _, want := range []string{"FROM native", "USER root",
		"apt-get install -y --no-install-recommends libfreetype-dev libicu-dev libjpeg62-turbo-dev libmagickwand-dev libpng-dev libwebp-dev;",
		"docker-php-ext-configure gd --with-freetype --with-jpeg --with-webp;",
		`docker-php-ext-install -j"$(nproc)" intl gd bcmath;`, "pecl install redis-6.1.0 imagick;",
		"docker-php-ext-enable redis imagick;", "USER cairo"} {
		if !strings.Contains(dev, want) {
			t.Errorf("Dockerfile lacks %q:\n%s", want, dev)
		}
	}
}
