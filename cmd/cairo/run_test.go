package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// cairo run is handed on to the app's runtime, with what follows it as it
// is, and to the newest one where no app is. A runtime from before it is
// named, not run.
func TestRun(t *testing.T) {
	e := newEnv(t)
	e.gh.cairo("v0.21.0", "8.4")
	app, elsewhere := t.TempDir(), t.TempDir()
	e.must(app, "init", "--cairo", "0.20", "--php", "8.4", "--no-composer")
	const old = "cairo run needs Cairo 0.21 or later, and this is 0.20.0"
	e.fails(app, old, "run", "job.php")
	e.fails(elsewhere, old, "run", "job.php")

	e.must(app, "upgrade")
	contains(t, "run", e.must(app, "run", "--threads", "2", "job.php", "a", "--b"),
		"runtime v0.21.0: run --threads 2 job.php a --b config="+filepath.Join(app, "cairo.yml"))
	contains(t, "run", e.must(elsewhere, "run", "job.php"), "runtime v0.21.0: run job.php config= ")
}

// In Docker the app's server has the container's name and cairo.yml's ports,
// and a script has neither, so it runs beside the server.
func TestRunInDocker(t *testing.T) {
	e := newEnv(t)
	e.gh.cairo("v0.21.0", "8.4")
	log := e.fakeDocker()
	e.vars = append(e.vars, "CAIRO_RUNTIME=docker")
	app := t.TempDir()
	write(t, app, "cairo.yml", "cairo: \"0.21\"\nphp: \"8.4\"\napp:\n  entry: main.php\nhttp:\n  - listen: 127.0.0.1:8000\n")
	write(t, app, "main.php", "<?php\n")
	write(t, app, "job.php", "<?php\n")
	if err := os.Mkdir(filepath.Join(app, "public"), 0o755); err != nil {
		t.Fatal(err)
	}
	runs := filepath.Join(log, "runs")
	for args, served := range map[string]bool{
		"":                               true,
		"main.php":                       true,
		"./main.php":                     true,
		"public":                         true,
		"--watch --threads 2 main.php":   true,
		"--config cairo.yml main.php":    true,
		"--config=cairo.yml --race":      true,
		"--mode classic job.php":         true,
		"--mode=classic job.php":         true,
		"--mode isolated main.php":       true,
		"--mode isolated job.php":        false,
		"job.php":                        false,
		"job.php main.php":               false,
		"--config cairo.yml job.php":     false,
		"-d memory_limit=1G job.php":     false,
		"-r echo(1);":                    false,
		"-m":                             false,
		"--ri json":                      false,
		"--php-ini cairo.yml -- job.php": false,
	} {
		os.Remove(runs)
		e.must(app, append([]string{"run"}, strings.Fields(args)...)...)
		cmd := read(t, runs)
		if got := strings.Contains(cmd, "--name cairo-") && strings.Contains(cmd, "-p 127.0.0.1:8000:8000"); got != served {
			t.Errorf("cairo run %s: served %v, want %v:\n%s", args, got, served, cmd)
		}
		want := "run " + args
		if served {
			want = strings.TrimSpace("run --listen :8000 " + args)
		}
		if !strings.HasSuffix(strings.TrimSpace(cmd), want) {
			t.Errorf("cairo run %s: the runtime was not given %q:\n%s", args, want, cmd)
		}
	}
}

// cairo init writes the server.php that its runtime can run: one that makes
// its server itself from the first release with cairo run on, and the one
// that returns its App for a release before it.
func TestInitWritesAServerForItsRuntime(t *testing.T) {
	e := newEnv(t)
	e.gh.cairo("v0.21.0", "8.4")
	for version, want := range map[string]struct{ file, not, next, octane string }{
		"0.20": {"return $app;", "new Server()", "\n  cairo serve ", "cairo php artisan octane:start"},
		"0.21": {"$http->serve();", "App;", "\n  cairo run ", "cairo run artisan octane:start"},
	} {
		app := t.TempDir()
		out := e.must(app, "init", "--cairo", version, "--php", "8.4", "--no-composer")
		server := read(t, filepath.Join(app, "server.php"))
		contains(t, "server.php of "+version, server, want.file)
		contains(t, "init of "+version, out, want.next)
		if strings.Contains(server, want.not) {
			t.Errorf("server.php of %s has %q:\n%s", version, want.not, server)
		}
		laravel := t.TempDir()
		write(t, laravel, "artisan", "<?php\n")
		contains(t, "init --octane of "+version, e.must(laravel, "init", "--octane", "--cairo", version, "--php", "8.4", "--no-composer"), want.octane)
	}
}
