// Package scaffold writes the files the CLI makes for an app: cairo.yml, a
// production php.ini and a server.php for cairo init, and the Dockerfiles
// of cairo docker and cairo build.
package scaffold

import (
	"bytes"
	"embed"
	"encoding/json"
	"strings"
	"text/template"
)

//go:embed templates/*.tmpl
var files embed.FS

var templates = template.Must(template.New("").
	Funcs(template.FuncMap{"join": strings.Join}).
	ParseFS(files, "templates/*.tmpl"))

// App is what cairo.yml of a new app says.
type App struct {
	Cairo     string // "0.18"
	PHP       string // "8.4"
	Framework string // "", "laravel" or "symfony"
}

// YAML is the cairo.yml of a new app.
func YAML(a App) []byte {
	data := struct {
		App
		Entry, Mode, PublicDir string
	}{App: a, Entry: "server.php", Mode: "fibers"}
	switch a.Framework {
	case "laravel":
		// config/cairo.php has the mode, as it has without the file.
		data.Mode, data.PublicDir = "", "public"
	case "symfony":
		data.Entry, data.Mode, data.PublicDir = "public/index.php", "", "public"
	}
	return render("cairo.yml.tmpl", data)
}

// PHPIni is the production php.ini of a new app.
func PHPIni() []byte { return render("php.ini.tmpl", nil) }

// Server is the server.php of a new app with no framework.
func Server() []byte { return render("server.php.tmpl", nil) }

// DockerIgnore is the .dockerignore next to the Dockerfile of cairo docker.
func DockerIgnore() []byte { return render("dockerignore.tmpl", nil) }

// Image is what an image of the app is built from.
type Image struct {
	Version  string   // the Cairo release: 0.18.0
	PHP      string   // 8.4
	Base     string   // the image it starts from
	Builder  string   // the builder image, when the app has native functions
	Build    []string // the builder's arguments, without -o
	Composer bool     // the app has a composer.json
	// ComposerImage installs the app's packages: composer:2, by its digest
	// where Docker Hub said it.
	ComposerImage string
	Laravel       bool
	Extensions    []string // PHP's own, built with docker-php-ext-install
	PECL          []string // name or name-version
}

// ComposerImage is Composer's image, by its tag.
const ComposerImage = "composer:2"

// Dockerfile is the Dockerfile of the app's production image.
func Dockerfile(img Image) []byte { return render("Dockerfile.tmpl", img.data()) }

// DevDockerfile is the image cairo build makes for an app with extensions.
func DevDockerfile(img Image) []byte { return render("Dockerfile.dev.tmpl", img.data()) }

type imageData struct {
	Image
	BuildCommand string
	Packages     []string
	Configure    []string
	PECLNames    []string
}

func (img Image) data() imageData {
	d := imageData{Image: img}
	if d.ComposerImage == "" {
		d.ComposerImage = ComposerImage
	}
	if img.Builder != "" {
		// The exec form: a value of cairo.yml is never read by a shell.
		args := append([]string{"/src/scripts/cairo-build"}, img.Build...)
		cmd, _ := json.Marshal(append(args, "-o", "/out/cairo"))
		d.BuildCommand = string(cmd)
	}
	d.Packages, d.Configure = packagesOf(img.Extensions, img.PECL)
	for _, p := range img.PECL {
		name, _, _ := strings.Cut(p, "-")
		d.PECLNames = append(d.PECLNames, name)
	}
	return d
}

func render(name string, data any) []byte {
	var buf bytes.Buffer
	if err := templates.ExecuteTemplate(&buf, name, data); err != nil {
		panic(err) // the templates are the binary's own
	}
	return buf.Bytes()
}
