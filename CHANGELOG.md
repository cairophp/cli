# Changelog

## [Unreleased]

## [0.3.0] - 2026-12-30

`cairo run` runs everything: a script with its arguments, a program that
starts its own servers, or a folder of PHP files. It comes with Cairo 0.21,
and `cairo init` writes an app for it.

### Added

- `cairo run`, the runtime's command for any PHP file: a script with its
  arguments, a program that starts its own servers, or a folder to serve. It
  needs Cairo 0.21 or later and says so with an older one. In Docker the
  ports of `cairo.yml` are published when it runs the app's `entry`, a folder,
  no file, or a file with `--mode classic`, which serves it to each request;
  any other file is a script, which can run beside the server.

### Changed

- `cairo init` writes a `server.php` that makes its server itself
  (`new Cairo\Http\Server()`, `serve()`) for an app on Cairo 0.21 or later,
  and names `cairo run` as the next step. With an older `--cairo` it writes
  the `Cairo\App` file as before.
- The cli is built on Cairo 0.21.0's packages, so it reads and checks the
  settings that its `cairo.yml` has new: `shared`, `hooks`,
  `non_blocking`, `blocking` and `limits.max_total_memory`.

## [0.2.1] - 2026-12-24

Two fixes, and the cli reads `cairo.yml` as Cairo 0.20 does. The `php.ini`
that `cairo init` writes describes the JIT as Cairo 0.20 runs it, and
`install.sh` installs by `SHA256SUMS` where the `gh` it finds is too old to
check an attestation.

### Changed

- The cli is built on Cairo 0.20.0's packages (`config`, `phpext`,
  `codegen`, `admin`), so it reads and checks `cairo.yml` as the runtime of
  0.20 does, `limits.max_running` included.

### Fixed

- The `php.ini` that `cairo init` writes said that the JIT is off and
  offered `opcache.jit = tracing` to turn it on. The runtime turns the JIT
  on by itself, and from PHP 8.4 without the locals it kept in registers
  (`1054`), because PHP 8.4 to 8.6 can hand a `catch` an old value of a
  local otherwise (php-src#24445): the file now says so, and offers the
  line that turns the JIT off.
- `install.sh` with a `gh` that cannot check an attestation (one from
  before `gh attestation verify --source-digest`, such as the 2.46 of
  Ubuntu's package) says that the check could not be made and installs by
  `SHA256SUMS`, as it does with no `gh`; `CAIRO_REQUIRE_ATTESTATION=1`
  still refuses.

## [0.2.0] - 2026-12-22

PHP extensions built into an app's static binary: `cairo ext add` pins
one of PHP's own, a PECL package, a PIE package or a folder of the app's
in `cairo.lock`, and `cairo build` has the release's builder compile what
the lock pins, with no network while it compiles. `cairo docker --scratch`
puts that binary on an empty image. Every download is checked against its
release's attestation as well as its `SHA256SUMS`, and the lock names a
release's images by their digest. It needs Cairo 0.18 or newer, and Cairo
0.19 for `cairo ext`, `cairo build` and `cairo docker --scratch`.

**Upgrading from 0.1.** `cairo upgrade --cli`, or `install.sh` again. A
release after Cairo 0.18.0 that shows no attestation is refused
(`CAIRO_REQUIRE_ATTESTATION=0` takes it by its `SHA256SUMS` alone).
`cairo build` needs Docker 23 or newer. The walk up to `cairo.yml` stops
at a folder that others may write: the CLI says so there, and
`CAIRO_CONFIG` names the file.

### Added

- PHP extensions from PECL, from PIE packages and from the app's own
  folders, built into Cairo's static binary: `cairo ext add --pecl apcu`,
  `--pie phpredis/phpredis` (with `--version` and `--option`) and
  `--folder ext/billing`, beside PHP's own by name. Each is pinned in
  `cairo.lock` as it is added: a PECL release by the SHA-256 of its
  archive, a PIE package by its commit and the hash of its files. The CLI
  reads Packagist's metadata itself and runs no PIE, and refuses a Zend
  extension, one that is not thread-safe, not for Linux or not for the
  app's PHP, and one that ships binaries alone. `cairo ext update` pins
  again and says what changed, `cairo ext check` names what
  `composer.json` requires and the runtime lacks, and the advisories that
  Packagist has of a pinned package are printed, by the tagged versions of
  its pinned commit: a pin whose version names another commit's tag says
  so, and a commit that is no tagged version makes every advisory of the
  package one that may apply. One whose affected versions cannot be read
  is printed as an advisory that may apply, and hides no other.
- `cairo build` compiles the pinned extensions into the release's static
  binary with the release's builder, in two steps: the sources are fetched
  and checked against their pins, then compiled with no network as an
  unprivileged user. Docker is sent the pins and the folders the build
  names, never the app's other files (`.env`, `.git`). `--strict` refuses
  a package with a known vulnerability, and `--debian` builds the Debian
  image with the same pins instead.
- `cairo docker --scratch` writes an image of the static binary on an empty
  base, with the CA certificates, `/tmp` and a user that is not root;
  `--debian` writes one on the Debian image, and `--strict` is as for
  `cairo build`.
- Every runtime the CLI installs, the skills archive and the CLI itself on
  `cairo upgrade --cli` are checked against their release's attestation
  (GitHub's build provenance, signed through Sigstore): built by the
  repository's release workflow, at the commit that the release's tag
  names. In Docker, the lock's image is checked by its digest. What an
  attestation does not vouch for is refused. A release from before
  attestations (Cairo up to 0.18.0, the CLI up to 0.1.1) has none and is
  installed with a warning. Every later release has one, so a later
  release that shows none, or whose check could not be made, is refused:
  `CAIRO_REQUIRE_ATTESTATION=0` installs it with a warning, and `=1`
  refuses the older releases too. `install.sh` checks the same with
  GitHub's CLI where it is installed and signed in; without it the script
  says so and goes by `SHA256SUMS`, and still refuses a later release
  whose attestation is missing. The release publishes its attestation as
  `attestation.sigstore.json`. The CLI is about 7 MB larger for it
  (sigstore-go).

### Changed

- A build of extensions makes the static binary (`.cairo/bin/cairo-runtime`)
  where it made the Debian image; `--debian` makes the image. A builder
  from before this release builds no extension, and says so.
- The Go modules and the Rust library of `build:` are built in the same two
  steps, and Docker is sent their folders alone, where the builder had the
  whole app mounted.
- `cairo build` needs Docker 23 or newer (BuildKit), and a folder of
  `build.go` is a folder below the app's (`.` is refused). The extensions of
  `cairo.lock` stay pinned through `cairo upgrade` and a change of PHP,
  with a word when they were pinned for another PHP.
- The Go modules that the CLI is built with are their newest releases
  (`golang.org/x/crypto` 0.62 among them).

### Fixed

- The runtime that the CLI starts on the machine is told that the
  `cairo.yml` in `CAIRO_CONFIG` was checked (`CAIRO_CONFIG_FOUND`), so the
  runtime, and the PHP its scripts start, read it again with the same owner
  checks. Docker mode is as before.
- `cairo build --debian` compares the image's extensions with those of the
  release's image only once that image was checked as the runtime's image
  is (by its attestation, or by its pinned digest for 0.18.0). Where it
  cannot be checked, the build says so and leaves the comparison out.
- A call to GitHub's API or to a registry, and the read of a release's
  `SHA256SUMS` or attestation, ends with an error after a minute when its
  peer stalls, as Sigstore's roots do: a command no longer waits for it.
- A runtime that is already in the store is checked against the lock's
  SHA-256 before it runs: the first time a lock names it and again when
  the file or the lock changes. The skills archive is checked each time it
  is used.
- The app's own runtime counts as built only while the folders that
  `build:` names are what it was built from: a change inside the app's own
  extension, Go module or Rust package went unnoticed, and `cairo serve`
  ran the old binary without a word. The files are read only when they
  look different from the last time (their names, sizes and times), so a
  command costs a listing of the folders. A runtime built by an older CLI
  from such a folder is built again once.
- A runtime has its place in the store only once it was checked and can
  run: a download that was stopped in the middle left a file there that
  later commands took by its SHA-256 and could not start.
- The lock names the release's native image and builder images by their
  digests too (`images:`), and `cairo docker` writes `composer:2` by its
  digest on Docker Hub: an app's own image is built from the same images
  on every machine. Where a registry cannot be read, the tag, with a word.
- `cairo build` mounts the app read-only into the builder and writes only
  `.cairo/bin`: the build scripts of an app's crates and modules, which
  run there as root, cannot change the app's files.
- `cairo install` locks the release's image by its digest as well as its
  tag (`ghcr.io/cairophp/cairo:0.18.0-php8.4@sha256:...`), read from the
  registry when the lock is written, so Docker mode and the generated
  Dockerfile run the same image on every machine. Where the registry
  cannot be read the image is locked by its tag, with a word.
- `cairo.lock` is read only as `cairo install` writes it: a canonical
  release tag, a PHP version, the release's own file names with SHA-256
  sums, the release's skills and its image (by tag, or by tag and
  digest). Anything else is refused with a word to remove it. The image
  comes after `--` in every `docker run`, `.cairo/build.json` names only
  the image `cairo build` makes, and the parts of a download's URL are
  escaped.
- The CLI looks for `cairo.yml` up the tree only through directories that
  you or root own, and refuses a `cairo.yml` or `cairo.lock` that belongs
  to another user, as git refuses a repository of another user's.
- `cairo status`, `reload`, `drain`, `stop` and `logs` speak only to a
  socket of yours in a directory that you alone may use, and `cairo logs`
  writes control characters as text when its output is a terminal.
- `cairo.yml` and `cairo.lock` are written through a temporary file with a
  name of its own, and keep their mode.

### Security

- A release from before attestations is taken only as it was published:
  Cairo 0.18.0 with the `SHA256SUMS` it was published with and its images
  by the digests they were published with, the CLI 0.1.0 and 0.1.1 (and
  `install.sh`) with their `SHA256SUMS`, whatever
  `CAIRO_REQUIRE_ATTESTATION` says. Every other release needs its
  attestation. Cairo older than 0.18.0 cannot read `cairo.yml`, and the
  CLI turns it away.
- An attestation vouches for a file or an image only under its own name,
  and only when its workflow ran at the release's tag.
- A lock of 0.18.0 that names its images by their tag alone runs them by
  the digests they were published with, with no registry asked; the lock
  file stays as it is until a command writes it (`cairo upgrade`,
  `cairo ext add`).
- A lock of a release after 0.18.0 names its images by their digest, and
  each image of a release is checked the first time the machine runs it
  (`cairo serve`, `cairo php` and the rest in Docker, and the builder of
  `cairo build`); the first use needs GitHub and Sigstore once.
- A runtime or skills archive that was taken without its attestation is
  checked again at its next use, and the skills archive has its path only
  once it was checked.
- A release is made from a tag on a commit of `main` whose name is a
  version: the release workflow starts only from a tag push and checks both
  before it builds.
- The walk up to `cairo.yml` stops at a folder that others may write and
  that is not the user's own (`/tmp`, a shared `/srv`), as well as at
  another user's. `cairo.yml` and `cairo.lock` are read only as a file that
  the user or root owns, through a link only that the user or root made:
  the owner and the kind are those of the file that was opened, and a FIFO
  is refused without waiting on it. The walk goes up the folders as they
  are, not as links name them. `.cairo/build.json` is written through a
  file of its own renamed over it, so a link at its name is not followed.
- `CAIRO_CONFIG` names the app's `cairo.yml` for the CLI as it does for the
  runtime: the CLI reads that file and the `cairo.lock` beside it, under
  the same checks, and does not walk. Where the walk stops at a `cairo.yml`
  in a folder of root's that others may write, it says so and names the
  file to set it to.

## [0.1.1] - 2026-12-17

### Fixed

- A CLI installed with `go install github.com/cairophp/cli/cmd/cairo@latest`
  says its version (`cairo version`, `cairo doctor`) instead of `dev`, and
  `cairo upgrade --cli` replaces it only with a newer release.

## [0.1.0] - 2026-12-17

The first release of the `cairo` command. It needs Cairo 0.18 or newer.

### Added

- The `cairo` command: `init`, `install`, `serve`, `php`, `funcs`, `status`,
  `reload`, `drain`, `stop`, `logs`, `upgrade` (and `upgrade --cli`), `ext`,
  `build`, `docker`, `gen`, `stubs`, `skills publish`, `doctor` and
  `version`, for Cairo 0.18 and newer, on Linux, macOS (Docker) and Windows
  (Docker).
- `install.sh`, which installs the newest release and checks it against its
  `SHA256SUMS`.

[Unreleased]: https://github.com/cairophp/cli/compare/v0.3.0...HEAD
[0.3.0]: https://github.com/cairophp/cli/compare/v0.2.1...v0.3.0
[0.2.1]: https://github.com/cairophp/cli/compare/v0.2.0...v0.2.1
[0.2.0]: https://github.com/cairophp/cli/compare/v0.1.1...v0.2.0
[0.1.1]: https://github.com/cairophp/cli/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/cairophp/cli/releases/tag/v0.1.0
