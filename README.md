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
current directory or above it.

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
for that release (`release.yml` on the tag, or on main for a release run by
hand). The attestation is the release's `attestation.sigstore.json`, or
GitHub's attestations API. In Docker the image of the lock is checked the
same way, by its digest (`image.yml`). A file that an attestation does not
vouch for is refused. Releases from before attestations (Cairo up to
0.18, the CLI up to 0.1) have none: they are installed with a warning, as
is a file whose check could not be made (GitHub or Sigstore cannot be
reached). `CAIRO_REQUIRE_ATTESTATION=1` refuses both. Sigstore's roots are
kept in `$CAIRO_HOME/sigstore`.

## Commands

| Command | What it does |
|---------|--------------|
| `cairo init` | Writes `cairo.yml`, a production `php.ini` and, for an app with no framework, a `server.php`; locks the newest release and installs it. `--laravel` and `--symfony` require the framework's package and set it up (Composer), `--octane` adds Laravel Octane's driver. With no flag it asks which framework, and never guesses. `--php 8.4` and `--cairo 0.18` pick the versions, `--no-composer` prints the Composer steps instead of running them. |
| `cairo install` | Installs the runtime of `cairo.lock`, writing the lock from `cairo.yml` first where it is missing or out of date. In Docker, pulls the image. |
| `cairo serve`, `cairo php`, `cairo funcs` | The runtime's commands, on the app's runtime with its `cairo.yml` (`CAIRO_CONFIG`). Their flags are the runtime's: `cairo serve --watch`, `cairo php artisan migrate`. |
| `cairo status` | What the running server serves, its PHP threads and the requests in flight, from the runtime's admin API. |
| `cairo reload`, `cairo drain`, `cairo stop` | New code without a restart; stop taking new requests (the readiness endpoint answers 503); stop the server. |
| `cairo logs [-f]` | The server's last 1,000 log lines, and with `-f` the new ones. |
| `cairo upgrade [VERSION]` | Moves the app to the newest Cairo, or to `VERSION`: `cairo.yml` (as precise as it was: `0.19` or `0.19.1`), `cairo.lock`, the runtime, the skills the app published and the stubs it requires. |
| `cairo upgrade --cli` | Replaces this command with its newest release, checked against the release's `SHA256SUMS` and its attestation. It changes nothing of the app. |
| `cairo ext add [--pecl] NAME...` | Adds PHP extensions to `cairo.yml`'s `build:`; an extension the runtime has already is not added. `cairo ext remove` takes them out, `cairo ext list` shows both lists and the runtime's own. |
| `cairo build` | Builds the app's own runtime from `build:` in Docker: the release's binary with the app's native functions in it (`build.go`, `build.rust`, through `ghcr.io/cairophp/cairo-builder`), or the release's Debian image with the app's extensions. `cairo serve` then runs it, and refuses to run without it when `build:` changed since. |
| `cairo docker` | Writes the app's `Dockerfile` (Composer's packages, the app's own runtime, `CAIRO_LISTEN=:8080`) and a `.dockerignore`. |
| `cairo gen` | PHP classes, service interfaces and clients for `.proto` files. Needs no runtime. |
| `cairo stubs` | Requires `cairophp/stubs` of the app's Cairo as a dev package, for the IDE and PHPStan. |
| `cairo skills publish` | Writes the skills of the app's Cairo release into `.agents/skills` and `.claude/skills`, which tell coding agents how to build on Cairo; `--laravel` and `--symfony` add the framework's. |
| `cairo doctor` | What the app runs on, and what is missing or out of date. |
| `cairo version` | The CLI's version, and the Cairo of the app here. |

## The environment

| Variable | Effect |
|----------|--------|
| `CAIRO_HOME` | Where the runtimes and the skills are kept (default `~/.cairo`) |
| `CAIRO_RUNTIME=docker` | Run the runtime in Docker on Linux too |
| `CAIRO_REQUIRE_ATTESTATION` | `1`: install nothing whose attestation was not checked (a release from before attestations, or GitHub or Sigstore out of reach) |
| `GITHUB_TOKEN` | Sent to GitHub's API alone, for its rate limit; never with a download |
| `CAIRO_GITHUB_API`, `CAIRO_GITHUB_URL` | A mirror of GitHub's API and downloads |

## License

Apache-2.0, as Cairo.
