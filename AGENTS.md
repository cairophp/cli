# Working on the cairo CLI

Instructions for coding agents (and people) changing this repository. The
runtime is [cairophp/cairo](https://github.com/cairophp/cairo), whose
AGENTS.md has the code standards this repository follows too: compare
solutions before picking one, write less code, no god files or functions,
never trust input, and say which tests ran and which skipped.

## What it is

`cairo` is the command people type, on Linux, macOS and Windows. It finds
the app (the `cairo.yml` in the current directory or above), installs the
Cairo runtime that `cairo.lock` pins, and runs it: on Linux as the process
itself (`syscall.Exec`), elsewhere in Docker. It reads `cairo.yml` with the
runtime's own `config` package, talks to a running server with its `admin`
package and generates gRPC code with its `codegen` package, so the CLI and
the runtime never read a file differently. It is pure Go (`CGO_ENABLED=0`).

## Map

| Path | What lives there |
|------|------------------|
| `cmd/cairo/` | The commands, a file each: `main.go` (the table of commands), `project.go` (finding the app, the lock), `runner.go` (the runtime on the machine or in Docker), `exec_unix.go`, `exec_windows.go`, `forward.go` (run, serve, php, funcs), `run.go` (which runtime has `cairo run`, and when it is the app's server), `install.go`, `init.go`, `composer.go`, `admin.go` (status, reload, drain, stop, logs: the socket, or `cairo admin` in the app's container), `upgrade.go`, `ext.go` (ext add, and writing the pins), `ext_update.go`, `ext_list.go` (ext list, ext check), `pins.go` (what `build:` names against the pins of `cairo.lock`), `build.go`, `build_context.go` (what Docker is sent: the pins and the folders a build names), `build_state.go` (`.cairo/build.json`), `build_inputs.go` (what a build is made of: `cairo.yml`, the pins and the files of the folders it names, by their hash, and by how they look for the commands that only ask whether it is current), `image.go` (which image builds what, read from its labels), `docker.go`, `skills.go`, `stubs.go`, `gen.go`, `doctor.go`, `version.go` |
| `cmd/cairo/cli_test.go`, `ext_test.go`, `fakegh_test.go` | End-to-end tests: the built CLI against a fake GitHub (and Packagist, PECL and the registry) whose runtime is a shell script that says how it was run, and a fake `docker` that keeps the Dockerfile and context it was given |
| `internal/installscript/` | A test alone: `install.sh` run against a `curl` and a `gh` of the test's own |
| `internal/release/` | GitHub's releases: the list, which one a version names, `SHA256SUMS`, and downloads that are kept only when their SHA-256 is the sum's; the registry's digests of images and their labels (`labels.go`) |
| `internal/extpin/` | Pins an extension of `build:` for `cairo.lock`: PECL's stable release and the SHA-256 of its archive, a PIE package's release from Packagist's metadata (checked with `phpext` before anything is downloaded) with its commit and the hash of its files, a folder's extension, and Packagist's advisories. Each source is unpacked through `phpext.Unpack` and its `config.m4` read; no code of it runs |
| `internal/archivetest/` | Archives for the tests, made in memory |
| `internal/lock/` | `cairo.lock`, and the names of a release's files and images |
| `internal/attest/` | The attestation of what the CLI downloads (GitHub's build provenance, a Sigstore bundle): made by the release workflow (`release.yml`, `image.yml`) at the commit that the release's tag names, which is what makes it this release's and no other's. An attestation is a file's only under the file's name. The releases published without attestations are pinned in `before.go`: the SHA-256 of each one's `SHA256SUMS` and the digest of each of its images; any other release is refused when its attestation is missing or could not be checked. `CAIRO_REQUIRE_ATTESTATION` is 1 for every release and 0 for none, and a pin that does not match is refused whatever it says. The releases of the end-to-end tests are no workflow's: `newEnv` sets it to 0 |
| `internal/store/` | The runtimes and the skills archives in `$CAIRO_HOME`. A download has its path only once its attestation was checked (and the runtime can run). A marker beside each file, and one in `images/` for each image the machine ran, remembers what an attestation vouched for; what was taken without one is checked again at its next use |
| `internal/selfupdate/` | `cairo upgrade --cli` |
| `internal/dockerrun/` | The `docker run` of the runtime, and the ports of `cairo.yml` |
| `internal/yamledit/` | Edits of `cairo.yml` that leave every other line as it was |
| `internal/tarx/` | The skills archive, unpacked through an `os.Root` |
| `internal/scaffold/` | The files the CLI writes (`templates/`): `cairo.yml`, `php.ini`, `server.php`, the Dockerfiles; `stage.go` writes the stages that build a runtime (the builder's two steps) and the Debian image's extensions, every value in a `RUN`'s exec form |

## Rules

- **The runtime owns the format.** A setting of `cairo.yml` is added in
  cairophp/cairo's `config` package first; the CLI reads it from there.
  `TestYAMLIsAValidFile` reads what `cairo init` writes with that package.
- **Nothing runs unchecked.** Every file downloaded is checked against its
  release's `SHA256SUMS` before it is kept (`release.Fetch`); a value of
  `cairo.yml` never reaches a shell (`step`, the exec form of a Dockerfile's
  `RUN`); an archive is unpacked inside its directory only.
- **The developer's files are theirs.** Change only the lines a command is
  about (`yamledit`), keep a file that is there unless `--force` says
  otherwise, and never guess the framework.
- **A build reads the lock.** `cairo ext add` and `cairo ext update` fetch
  and pin; a build compiles what `cairo.lock` pins and refuses a name of
  `build:` that has no pin. Its sources are fetched in one step and
  compiled in another with no network, and `cairo build` sends Docker the
  pins and the folders the build names, never the whole app.
- **No network in tests.** The tests serve GitHub, Packagist and PECL
  themselves (`CAIRO_GITHUB_API`, `CAIRO_GITHUB_URL`, `CAIRO_PACKAGIST_URL`,
  `CAIRO_PECL_URL`).
- **Every system builds.** CI builds for Linux, macOS and Windows on amd64
  and arm64; code for one system goes in a file with its build tag.

## Building and testing

```sh
go test ./...
go build -o cairo ./cmd/cairo
```

## Releasing

Add the release's section to `CHANGELOG.md`, merge it to `main`, then push
the tag on that commit of `main` (`git tag v0.1.0 && git push origin
v0.1.0`). Only the repository's admins can: the ruleset "release tags"
keeps every other push from creating, moving or deleting a `v*` tag. The
tag push is the only way the `release` workflow starts; it stops unless the
tag is a version on a commit of `main`, then publishes the binaries,
`SHA256SUMS` and their attestation. A published release cannot be changed
(immutable releases): what is wrong in it is fixed in a new version.
