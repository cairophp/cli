// Package scaffold writes the files the CLI makes for an app: cairo.yml, a
// production php.ini and a server.php for cairo init, and the Dockerfiles
// of cairo docker and cairo build.
package scaffold

import (
	"bytes"
	"embed"
	"text/template"
)

//go:embed templates/*.tmpl
var files embed.FS

var templates = template.Must(template.New("").ParseFS(files, "templates/*.tmpl"))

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

// Server is the server.php of a new app with no framework: a program that
// starts its server itself, for a runtime that has `cairo run`, and the file
// that returns its App for an older one.
func Server(run bool) []byte {
	if run {
		return render("server.php.tmpl", nil)
	}
	return render("server-app.php.tmpl", nil)
}

// DockerIgnore is the .dockerignore next to the Dockerfile of cairo docker.
func DockerIgnore() []byte { return render("dockerignore.tmpl", nil) }

// Image is what an image of the app is built from.
type Image struct {
	Version  string // the Cairo release: 0.18.0
	PHP      string // 8.4
	Base     string // the image it starts from: the release's, or its Debian image
	Composer bool   // the app has a composer.json
	// ComposerImage installs the app's packages: composer:2, by its digest
	// where Docker Hub said it.
	ComposerImage string
	Laravel       bool
	Scratch       bool     // the image has nothing but Cairo and the app (cairo docker --scratch)
	Runtime       *Runtime // Cairo's binary that the builder makes for the app
	Debian        *Debian  // the extensions that the Debian image adds
}

// ComposerImage is Composer's image, by its tag.
const ComposerImage = "composer:2"

// Dockerfile is the Dockerfile of the app's production image.
func Dockerfile(img Image) []byte { return render("Dockerfile.tmpl", img.data()) }

// BuildDockerfile is what cairo build builds the app's runtime with: the
// builder's stage, and the binary alone as its output.
func BuildDockerfile(img Image) []byte { return render("Dockerfile.build.tmpl", img.data()) }

// DevDockerfile is the Debian image that cairo build --debian makes.
func DevDockerfile(img Image) []byte { return render("Dockerfile.dev.tmpl", img.data()) }

type imageData struct {
	Image
	RuntimeStage []string // the builder's stage
	Out          string   // where it writes the binary
	DebianStages []string // the stages that build the extensions in Debian
	From         string   // the stage the image is FROM
	DebianFinal  []string // what the image takes of the extensions' stage
}

func (img Image) data() imageData {
	d := imageData{Image: img, From: img.Base}
	if d.ComposerImage == "" {
		d.ComposerImage = ComposerImage
	}
	if r := img.Runtime; r != nil {
		d.RuntimeStage, d.Out = r.stage(), r.out()
	}
	if deb := img.Debian; deb != nil {
		d.DebianStages, d.From, d.DebianFinal = deb.stages(img.Base)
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
