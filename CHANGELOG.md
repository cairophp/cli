# Changelog

## [Unreleased]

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
