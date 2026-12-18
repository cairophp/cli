# Changelog

## [Unreleased]

### Added

- Every runtime the CLI installs, the skills archive and the CLI itself on
  `cairo upgrade --cli` are checked against their release's attestation
  (GitHub's build provenance, signed through Sigstore): built by the
  repository's release workflow for that release. In Docker, the lock's
  image is checked by its digest. What an attestation does not vouch for
  is refused; a release from before attestations, or a check that could
  not be made, is installed with a warning, and refused under
  `CAIRO_REQUIRE_ATTESTATION=1`. `install.sh` checks the same with
  GitHub's CLI where it is installed and signed in. The release publishes
  its attestation as `attestation.sigstore.json`. The CLI is about 7 MB
  larger for it (sigstore-go).

### Fixed

- A runtime that is already in the store is checked against the lock's
  SHA-256 before it runs: the first time a lock names it and again when
  the file or the lock changes. The skills archive is checked each time it
  is used.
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

[Unreleased]: https://github.com/cairophp/cli/compare/v0.1.1...HEAD
[0.1.1]: https://github.com/cairophp/cli/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/cairophp/cli/releases/tag/v0.1.0
