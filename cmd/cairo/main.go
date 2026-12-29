// Command cairo is the command line of Cairo, the PHP application server:
// it sets an app up (cairo init), installs the runtime its cairo.lock names
// and runs it (cairo run, and cairo serve and cairo php for a runtime from
// before it), talks to the server that runs (cairo status, reload, logs),
// builds the app's own runtime and image, and generates what the app needs
// from Cairo (gRPC code, stubs, the skills of coding agents). The runtime
// itself is cairophp/cairo's cairo-runtime.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/cairophp/cli/internal/attest"
	"github.com/cairophp/cli/internal/release"
	"github.com/cairophp/cli/internal/selfupdate"
	"github.com/cairophp/cli/internal/store"
)

// version is the CLI's, set by the release build (-X main.version), or
// by builtVersion from what `go install` recorded.
var version = "dev"

const usage = `cairo: the command line of Cairo, the PHP application server

Usage:
  cairo init [--laravel | --symfony] [--octane] [--php 8.4] [--cairo 0.19] [--force] [--no-composer]
  cairo install                  install the runtime of cairo.lock (written from cairo.yml when missing)
  cairo run [flags] [file [args] | folder]
                                 run a PHP file, a script or one that starts servers; serve a folder
                                 (from Cairo 0.21 on; with no file, the entry of cairo.yml)
  cairo serve [flags] [file]     serve the app (every Cairo; cairo run does it too)
  cairo php [args]               PHP's command line (every Cairo; cairo run does it too)
  cairo funcs [args]             the native functions of the app's runtime
  cairo status                   what the app's server runs, and its threads
  cairo reload | drain | stop    new code, stop taking requests, stop the server
  cairo logs [-f]                the server's last log lines
  cairo upgrade [VERSION]        move the app to a newer Cairo (cairo.yml, cairo.lock, skills, stubs)
  cairo upgrade --cli            replace this command with its newest release
  cairo ext add NAME...          add PHP's own extensions to the app's runtime, pinned in cairo.lock
  cairo ext add --pecl NAME[-VERSION]... | --pie VENDOR/PACKAGE [--version ^6.3] | --folder PATH
                                 [--option --enable-x]...: from PECL, PIE (Packagist) or the app
  cairo ext update [NAME...]     pin them again, to the newest that cairo.yml allows
  cairo ext remove NAME...       take them out again
  cairo ext list | check         the app's extensions and the runtime's; composer.json's it lacks
  cairo build [--debian] [--strict]
                                 build the app's own runtime: its extensions and native functions
  cairo docker [--scratch | --debian] [--strict] [--force]
                                 write a Dockerfile and a .dockerignore for the app
  cairo gen [--out DIR] [-I DIR] FILE.proto...
  cairo stubs                    add cairophp/stubs of the app's Cairo for the IDE and PHPStan
  cairo skills publish [--laravel] [--symfony] [--dir DIR]...
  cairo doctor                   what the app runs on, and what is missing
  cairo version

The app is the one whose cairo.yml is in the current directory or above it.
On Linux the runtime runs on the machine; elsewhere, and with
CAIRO_RUNTIME=docker, it runs in Docker. Runtimes are kept in $CAIRO_HOME
(~/.cairo).
`

// cli is what the commands share.
type cli struct {
	out  io.Writer
	errw io.Writer
	gh   *release.Client
	// attest checks what is downloaded against its release's attestation.
	attest *attest.Checker
}

type command func(ctx context.Context, c *cli, args []string) error

var commands = map[string]command{
	"init":    initCommand,
	"install": installCommand,
	"run":     forward("run"),
	"serve":   forward("serve"),
	"php":     forward("php"),
	"funcs":   forward("funcs"),
	"status":  statusCommand,
	"reload":  adminPost("reload"),
	"drain":   adminPost("drain"),
	"stop":    adminPost("stop"),
	"logs":    logsCommand,
	"upgrade": upgradeCommand,
	"ext":     extCommand,
	"build":   buildCommand,
	"docker":  dockerCommand,
	"gen":     genCommand,
	"stubs":   stubsCommand,
	"skills":  skillsCommand,
	"doctor":  doctorCommand,
	"version": versionCommand,
}

func main() {
	if exe, err := os.Executable(); err == nil {
		selfupdate.Clean(exe)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	gh := release.New()
	err := run(ctx, &cli{out: os.Stdout, errw: os.Stderr, gh: gh, attest: attest.New(gh, os.Stderr, sigstoreCache())}, os.Args[1:])
	stop()
	var exit exitError
	switch {
	case errors.As(err, &exit):
		os.Exit(int(exit))
	case err != nil:
		fmt.Fprintln(os.Stderr, "cairo:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, c *cli, args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(c.out, usage)
		return nil
	}
	if args[0] == "--version" {
		args[0] = "version"
	}
	cmd, ok := commands[args[0]]
	if !ok {
		fmt.Fprint(c.errw, usage)
		return fmt.Errorf("no command %q", args[0])
	}
	return cmd(ctx, c, args[1:])
}

// exitError ends the CLI with a status and no message: a command that ran
// another said what went wrong itself.
type exitError int

func (e exitError) Error() string { return fmt.Sprintf("exit status %d", int(e)) }

// sigstoreCache is where TUF keeps Sigstore's roots: beside the runtimes.
func sigstoreCache() string {
	home, err := store.Home()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "sigstore")
}
