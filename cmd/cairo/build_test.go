package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cairophp/cli/internal/scaffold"
)

// The builder sees the app read-only and writes only the binary's folder.
func TestBuilderRunMountsTheAppReadOnly(t *testing.T) {
	r := &scaffold.Runtime{Builder: "builder", Legacy: true, Args: []string{"--with", "/app/go/x"}}
	for _, owner := range []string{"", "1000:1000"} {
		args := builderRun("/home/me/app", "/home/me/app/.cairo/bin", r, owner)
		line := strings.Join(args, " ")
		if !slices.Contains(args, "/home/me/app:/app:ro") || !slices.Contains(args, "/home/me/app/.cairo/bin:/app/.cairo/bin") {
			t.Errorf("owner %q: %s", owner, line)
		}
		if strings.Contains(line, "/home/me/app:/app ") || !strings.HasSuffix(line, "--with /app/go/x -o /app/.cairo/bin/cairo-runtime") {
			t.Errorf("owner %q: %s", owner, line)
		}
	}
}

// Docker gives those mounts the meaning the build counts on: the app
// cannot be written, the binary's folder can. Skipped without Docker.
func TestBuilderMountsInDocker(t *testing.T) {
	if _, err := exec.LookPath("docker"); err != nil || os.Getenv("CAIRO_TEST_DOCKER") == "" {
		t.Skip("CAIRO_TEST_DOCKER is not set")
	}
	app := t.TempDir()
	bin := filepath.Join(app, ".cairo", "bin")
	os.MkdirAll(bin, 0o777)
	os.Chmod(bin, 0o777)
	args := builderRun(app, bin, &scaffold.Runtime{Builder: "alpine:3.20", Legacy: true}, "")
	i := slices.Index(args, "--")
	run := append(append([]string{}, args[:i]...), "--entrypoint", "sh", "--", "alpine:3.20", "-c",
		"touch /app/.git-hook 2>/dev/null && echo app-written; touch /app/.cairo/bin/cairo-runtime && echo bin-written")
	out, err := exec.Command("docker", run...).CombinedOutput()
	if err != nil || strings.Contains(string(out), "app-written") || !strings.Contains(string(out), "bin-written") {
		t.Errorf("%s, %v: want the app read-only and the binary's folder written", out, err)
	}
}
