package scaffold

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// Runtime is Cairo's binary that the builder image makes for the app: the
// extensions that cairo.lock pins and the app's native functions compiled
// in.
type Runtime struct {
	Builder string   // the builder image, by its digest
	Legacy  bool     // a builder in one step: it has no io.cairophp.cairo-build label
	Copy    []string // the app's files that the build reads: relative, with slashes
	APK     []string // Alpine packages that the build adds (cairo.yml's build.apk)
	Args    []string // the builder's arguments, without -o
}

// Where the builder writes the binary: as its own user under /work, or,
// in one step, as root.
const (
	builderOut = "/work/out/cairo"
	legacyOut  = "/out/cairo"
)

func (r *Runtime) out() string {
	if r.Legacy {
		return legacyOut
	}
	return builderOut
}

// stage is the builder's stage. A builder in two steps fetches what the
// pins name first, then compiles with no network, as its own user, and
// sees the app's files that the build reads and nothing else.
func (r *Runtime) stage() []string {
	if r.Legacy {
		return []string{"",
			"# Cairo's binary with the app's native functions compiled in (cairo.yml's",
			"# build:). This release's builder runs in one step, as root, on the whole",
			"# app; a newer one (cairo upgrade) compiles with no network, as its own user.",
			"FROM " + r.Builder + " AS runtime",
			"COPY . /app",
			execForm("RUN", "/src/scripts/cairo-build", r.Args, "-o", legacyOut)}
	}
	lines := []string{"",
		"# Cairo's binary with what cairo.yml's build: adds compiled in, made by",
		"# Cairo's builder from cairo.lock's pins: it fetches each source and checks",
		"# it against its pin, then compiles with no network, as its own user. It",
		"# sees the files of the app that the build reads, and nothing else.",
		"FROM " + r.Builder + " AS runtime"}
	if len(r.APK) > 0 {
		lines = append(lines, execForm("RUN", "apk", "add", "--no-cache", r.APK))
	}
	for _, f := range r.Copy {
		lines = append(lines, execForm("COPY", f, "/app/"+f))
	}
	return append(lines, "USER builder",
		execForm("RUN", "cairo-build", "fetch", r.Args),
		execForm("RUN --network=none", "cairo-build", r.Args, "-o", builderOut))
}

// Debian is how the Debian image builds cairo.lock's extensions: as the
// official PHP image builds one (docker-php-ext-install), PHP's own from
// PHP's source and the others from their pinned sources, which the image's
// cairo-ext fetches and checks.
type Debian struct {
	Packages  []string   // apt's packages that the extensions are built against
	Copy      []string   // cairo.lock and the app's folders, relative
	Sources   bool       // pins of PECL, PIE or the app's folders, which cairo-ext places
	Strict    bool       // a known vulnerability of a PIE package stops the build
	Configure [][]string // docker-php-ext-configure's arguments, one list for each
	Install   []string   // the extensions, in cairo.lock's order
}

// stages are the stages that build the extensions, the stage that the
// image is FROM, and what the image takes of them: the image keeps apt's
// packages, whose libraries the extensions link, and takes the modules
// and their ini files; PHP's source, the sources of the extensions and the
// network stay in the stage that built them.
func (d *Debian) stages(base string) (stages []string, from string, final []string) {
	if len(d.Install) == 0 {
		return nil, base, nil
	}
	from = base
	if len(d.Packages) > 0 {
		stages = append(stages, "",
			"# The libraries that the extensions are built against, which the image keeps.",
			"FROM "+base+" AS debian-libs",
			"USER root",
			execForm("RUN", "sh", "-c", `apt-get update && apt-get install -y --no-install-recommends "$@" && rm -rf /var/lib/apt/lists/*`,
				"apt-get", d.Packages))
		from = "debian-libs"
	}
	stages = append(stages, "",
		"# The extensions of cairo.lock, built as the official PHP image builds one",
		"# (docker-php-ext-install), with no network once their sources are there.",
		"FROM "+from+" AS extensions",
		"USER root")
	for _, f := range d.Copy {
		stages = append(stages, execForm("COPY", f, "/ext/"+f))
	}
	stages = append(stages, execForm("RUN", "docker-php-source", "extract"))
	if d.Sources {
		args := []string{"cairo-ext", "sources", "-lock", "/ext/cairo.lock", "-into", "/usr/src/php/ext"}
		if d.Strict {
			args = append(args, "-strict")
		}
		stages = append(stages, "# The sources that cairo.lock pins, each fetched and checked against its pin.",
			execForm("RUN", args))
	}
	for _, c := range d.Configure {
		stages = append(stages, execForm("RUN --network=none", "docker-php-ext-configure", c))
	}
	stages = append(stages, execForm("RUN --network=none", "sh", "-c", `docker-php-ext-install -j"$(nproc)" "$@"`,
		"docker-php-ext-install", d.Install))
	final = []string{
		"COPY --from=extensions /usr/local/lib/php/extensions/ /usr/local/lib/php/extensions/",
		"COPY --from=extensions /usr/local/etc/php/conf.d/ /usr/local/etc/php/conf.d/",
		"USER cairo",
	}
	return stages, from, final
}

// execForm is an instruction in the exec form, a JSON list that no shell
// reads, of its arguments: strings, and lists of them.
func execForm(instr string, args ...any) string {
	var list []string
	for _, a := range args {
		switch a := a.(type) {
		case string:
			list = append(list, a)
		case []string:
			list = append(list, a...)
		default:
			panic(fmt.Sprintf("execForm: %T", a))
		}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(list); err != nil {
		panic(err) // strings alone
	}
	return instr + " " + strings.TrimSuffix(buf.String(), "\n")
}
