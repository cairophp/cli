# cairo

The command line of [Cairo](https://github.com/cairophp/cairo), the PHP
application server in one Go binary. `cairo` sets an app up, installs the
Cairo runtime that the app pins and runs it, talks to the server that runs,
builds the app's own runtime and image, and writes what the app needs from
Cairo: gRPC code, IDE stubs and the skills of coding agents.

```sh
curl -fsSL https://raw.githubusercontent.com/cairophp/cli/main/install.sh | sh
cd my-app
cairo init            # cairo.yml, a production php.ini, cairo.lock, the runtime
cairo serve --watch   # http://127.0.0.1:8000
```

On Windows, download `cairo-windows-amd64.exe` from the
[releases](https://github.com/cairophp/cli/releases) and rename it `cairo.exe`.
With Go: `go install github.com/cairophp/cli/cmd/cairo@latest`.

## The runtime and the CLI

Cairo is two programs. The **runtime** (`cairo-runtime`, from
cairophp/cairo) is the server: Linux only, one binary per release and PHP
version, and the image `ghcr.io/cairophp/cairo`. The **CLI** (`cairo`, this
repository) is what you type, on Linux, macOS and Windows: it finds the app,
installs the runtime the app pins and hands the command to it.

- **On Linux** the runtime runs on the machine. `cairo serve` becomes
  `cairo-runtime serve`, with the same process id, so a signal or a
  service manager reaches the runtime as it would reach it run by hand.
- **On macOS and Windows** the runtime runs in Docker: the app's directory is
  the container's `/app`, the ports of `cairo.yml`'s servers are published, a
  server on the loopback address is published on the machine's loopback, and
  the variables that `cairo.yml` names (`${NAME}`) are passed in. Set
  `CAIRO_RUNTIME=docker` to run it so on Linux too.

The runtimes are kept in `$CAIRO_HOME` (default `~/.cairo`):
`runtimes/v0.18.0/php8.4/cairo-runtime`.

## The app: cairo.yml and cairo.lock

`cairo.yml`, in the app's root, says which Cairo and PHP the app runs on, the
php.ini it uses, its PHP threads, its limits and its servers. The runtime and
the CLI read it with the same code (the `config` package of cairophp/cairo),
and the docs describe each setting: [cairo.yml](https://cairophp.github.io/docs/docs.html#configuration).
A command finds the app as git finds a repository: the `cairo.yml` in the
current directory or above it. It looks only in folders that are yours, or
root's that only root may write (not `/tmp` or a shared folder), and takes a
`cairo.yml` or `cairo.lock` only when it is a file of yours or root's, and a
link to one only when you or root made the link. Where it stops at a
`cairo.yml` in a folder of root's that others may write, it says so:
`CAIRO_CONFIG=path/cairo.yml` names the file instead, as it does for the
runtime, and the CLI then reads that file (under the same checks) and the
`cairo.lock` beside it, and looks for no other.

```yaml
cairo: "0.18"
php: "8.4"
app:
  entry: server.php
php_ini: php.ini     # without it: Cairo's defaults, and no php.ini of the machine
http:
  - listen: ${CAIRO_LISTEN:-127.0.0.1:8000}
```

`cairo.lock`, next to it, is the exact release (`v0.18.1`) and the SHA-256 of
each file of it that the CLI downloads, so every machine of the app runs the
same bytes. Commit both. A command writes the lock when it is missing or when
`cairo.yml` asks for another release than the lock has. Every download is
checked against the release's `SHA256SUMS`, and the runtime of the lock is
checked against the lock before it runs.

Every runtime the CLI installs, and the CLI itself on `cairo upgrade --cli`,
is also checked against its release's attestation: signed through Sigstore
by GitHub, it says the file was built by the repository's release workflow
(`release.yml`, run by the push of the release's tag) at the
commit that the release's tag names. The attestation is the release's
`attestation.sigstore.json`, or GitHub's attestations API, and it must name
the file it is for. In Docker the image of the lock is checked the same
way, by its digest (`image.yml` at the release's tag), the first time the machine runs it, and
`cairo build` checks the builder it starts from. A file that an
attestation does not vouch for is refused. Releases from before
attestations have none: Cairo 0.18.0 is taken only with the `SHA256SUMS`
it was published with and its images only by the digests they were
published with, and the CLI 0.1.0 and 0.1.1 by their `SHA256SUMS`. Cairo
older than 0.18.0 cannot read `cairo.yml`, and the CLI runs none of it.
Every later release has an attestation: one that shows none, or whose
check could not be made (GitHub or Sigstore cannot be reached), is
refused, so the first use of a release on a machine needs the network
once. `CAIRO_REQUIRE_ATTESTATION=0` installs it with a warning, for a
network that cannot reach Sigstore, and `=1` refuses the releases from
before attestations too. A file taken without its attestation is checked
again at its next use. Sigstore's roots are kept in `$CAIRO_HOME/sigstore`.

## Extensions

An app adds PHP extensions in `cairo.yml`'s `build:`, from four places,
and `cairo.lock` pins each one: a build compiles what the lock pins and
nothing else, so every machine builds the same sources.

| `cairo ext add` | In `cairo.yml` | The pin in `cairo.lock` |
|-----------------|----------------|-------------------------|
| `soap intl` | `build.extensions` | PHP's own: the source of the release's PHP, checked against php.net's SHA-256 |
| `--pecl apcu` | `build.pecl` | the version, and the SHA-256 of PECL's archive |
| `--pie phpredis/phpredis` | `build.pie` | the commit, and the SHA-256 of its files (go.sum's `h1:`): GitHub makes the archive of a commit when it is asked, and promises the files, not the bytes |
| `--folder ext/billing` | `build.folders` | the folder: the app's own code |

`--version ^6.3` takes a Composer constraint for a PIE package (its newest
stable release by default), and `--option --enable-redis-zstd` an option of
the extension's configure, for a PIE package or a folder. The CLI reads
Packagist's metadata itself; [PIE](https://github.com/php/pie)'s program
never runs. A package is refused before anything is downloaded when its
metadata says it is a Zend extension (Xdebug: the Debian image and the
glibc binary load it as a file), not thread-safe, not for Linux, not for
the app's PHP, or binaries alone. The first pin of a package is trusted
once, with its repository and commit printed; `cairo ext update` pins
again and prints what changed. Packagist's security advisories of the
pinned packages are printed at each pin and each build, by the tagged
versions that Packagist has for the pinned commit, not by the version
`cairo.lock` names: a pin whose version is another commit's says so, and
a commit that is no tagged version makes every advisory of its package
one that may apply. `--strict` refuses to build with an advisory that
applies. An advisory whose versions cannot be read is printed as one that
may apply, and `--strict` refuses that too.

`cairo build` compiles the extensions into the release's static binary in
Docker, with the builder of the release, by its digest: one step fetches
the sources and checks each against its pin, and the next compiles them
with no network (`RUN --network=none`), as an unprivileged user. What the
build sees of the app is the pins and the folders it names: no `.env`, no
`.git`. `cairo build --debian` builds the Debian image of the release with
the same pins instead (`docker-php-ext-install`), for an extension that
needs a library with no static build on Alpine. `cairo docker` writes the
same build into the app's image; with `--scratch` the image is the static
binary and little more (about 40 MB), with no shell, so `exec()`, `mail()`
and Composer's scripts have nothing to run. A build needs Docker 23 or
newer (BuildKit).

## Commands

| Command | What it does |
|---------|--------------|
| `cairo init` | Writes `cairo.yml`, a production `php.ini` and, for an app with no framework, a `server.php`; locks the newest release and installs it. `--laravel` and `--symfony` require the framework's package and set it up (Composer), `--octane` adds Laravel Octane's driver. With no flag it asks which framework, and never guesses. `--php 8.4` and `--cairo 0.18` pick the versions, `--no-composer` prints the Composer steps instead of running them. |
| `cairo install` | Installs the runtime of `cairo.lock`, writing the lock from `cairo.yml` first where it is missing or out of date. In Docker, pulls the image. |
| `cairo run` | Runs any PHP file on the app's runtime, once, from top to bottom: a script with its arguments (`cairo run artisan migrate`), or a program that starts servers itself. Serves a folder (`cairo run public/`), and with no file runs the `entry` of `cairo.yml`. Its flags stand before the file: `cairo run --watch server.php`. From Cairo 0.21 on. In Docker, the ports of `cairo.yml` are published for the `entry`, a folder, no file, or a file with `--mode classic`; any other file is a script, which can run beside the server. |
| `cairo serve`, `cairo php`, `cairo funcs` | The runtime's other commands, on the app's runtime with its `cairo.yml` (`CAIRO_CONFIG`). Their flags are the runtime's: `cairo serve --watch`, `cairo php artisan migrate`. With a Cairo before 0.21, which has no `cairo run`, the first two serve the app and run its scripts. |
| `cairo status` | What the running server serves, its PHP threads and the requests in flight, from the runtime's admin API. |
| `cairo reload`, `cairo drain`, `cairo stop` | New code without a restart; stop taking new requests (the readiness endpoint answers 503); stop the server. |
| `cairo logs [-f]` | The server's last 1,000 log lines, and with `-f` the new ones. |
| `cairo upgrade [VERSION]` | Moves the app to the newest Cairo, or to `VERSION`: `cairo.yml` (as precise as it was: `0.19` or `0.19.1`), `cairo.lock`, the runtime, the skills the app published and the stubs it requires. |
| `cairo upgrade --cli` | Replaces this command with its newest release, checked against the release's `SHA256SUMS` and its attestation. It changes nothing of the app. |
| `cairo ext add NAME...` | Adds PHP extensions to `cairo.yml`'s `build:` and pins them in `cairo.lock` (see [Extensions](#extensions)): PHP's own by name, `--pecl NAME`, `--pie VENDOR/PACKAGE` or `--folder PATH`; an extension the runtime has already is not added. `cairo ext update [NAME...]` pins them again and says what changed, `cairo ext remove` takes them out, `cairo ext list` shows them with their pins and the runtime's own, and `cairo ext check` names those that `composer.json` requires (`ext-redis`) and the runtime lacks. |
| `cairo build` | Builds the app's own runtime from `build:` in Docker: the release's static binary with the app's extensions and native functions (`build.go`, `build.rust`) in it, through `ghcr.io/cairophp/cairo-builder`, into `.cairo/bin/cairo-runtime`. `--debian` builds the release's Debian image with the extensions instead, and `--strict` refuses a package with a known vulnerability. `cairo serve` then runs what was built, and refuses to run without it when `build:` changed since. |
| `cairo docker` | Writes the app's `Dockerfile` (Composer's packages, the app's own runtime, `CAIRO_LISTEN=:8080`) and a `.dockerignore`. `--scratch` puts the static binary on an empty image, `--debian` builds on the Debian image, `--strict` is as for `cairo build`, and `--force` writes over the files that are there. |
| `cairo gen` | PHP classes, service interfaces and clients for `.proto` files. Needs no runtime. |
| `cairo stubs` | Requires `cairophp/stubs` of the app's Cairo as a dev package, for the IDE and PHPStan. |
| `cairo skills publish` | Writes the skills of the app's Cairo release into `.agents/skills` and `.claude/skills`, which tell coding agents how to build on Cairo; `--laravel` and `--symfony` add the framework's. |
| `cairo doctor` | What the app runs on, and what is missing or out of date. |
| `cairo version` | The CLI's version, and the Cairo of the app here. |

## The environment

| Variable | Effect |
|----------|--------|
| `CAIRO_HOME` | Where the runtimes and the skills are kept (default `~/.cairo`) |
| `CAIRO_CONFIG` | The app's `cairo.yml`, instead of the one here or above; its `cairo.lock` is the one beside it |
| `CAIRO_RUNTIME=docker` | Run the runtime in Docker on Linux too |
| `CAIRO_REQUIRE_ATTESTATION` | What becomes of a download whose attestation could not be checked. Unset: refused for a release that has attestations (after Cairo 0.18.0, the CLI 0.1.1); one from before them is checked against the `SHA256SUMS` and image digests it was published with. `1`: refused for every release. `0`: a warning for every release. An attestation that does not vouch, or a `SHA256SUMS` or image that is not the one published before attestations, is refused whatever this says |
| `GITHUB_TOKEN` | Sent to GitHub's API alone, for its rate limit; never with a download |
| `CAIRO_GITHUB_API`, `CAIRO_GITHUB_URL` | A mirror of GitHub's API and downloads |
| `CAIRO_PACKAGIST_URL`, `CAIRO_PECL_URL` | A mirror of Packagist and of PECL, for `cairo ext add` and `cairo ext update` |

## License

Apache-2.0, as Cairo.
