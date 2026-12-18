package dockerrun

import (
	"slices"
	"strings"
	"testing"

	"github.com/cairophp/cairo/config"
)

func TestPortsOfTheFile(t *testing.T) {
	f := &config.File{
		HTTP: []config.HTTP{{Listen: "127.0.0.1:8000"}, {Listen: ":9000"}, {Listen: "localhost:9100"}},
		GRPC: []config.GRPC{{Listen: "0.0.0.0:50051"}, {Listen: "10.0.0.5:50052"}},
	}
	s := Ports(f)
	if s.Listen != ":8000" {
		t.Errorf("Listen = %q: the first server on loopback must listen on the container's addresses", s.Listen)
	}
	want := []string{"127.0.0.1:8000:8000", "9000:9000", "50051:50051", "50052:50052"}
	if !slices.Equal(s.Publish, want) {
		t.Errorf("Publish = %v, want %v", s.Publish, want)
	}
	if len(s.Warnings) != 2 {
		t.Errorf("Warnings = %v, want the second loopback server and the address the container lacks", s.Warnings)
	}
}

func TestCommand(t *testing.T) {
	got := strings.Join(Run{
		Image: "img", Dir: "/home/me/app", Workdir: "/app/sub", User: "1000:1000", Name: "cairo-x", TTY: true,
		Publish: []string{"127.0.0.1:8000:8000"}, Env: []string{"CAIRO_CONFIG=/app/cairo.yml", "DB_URL"},
		Binary: "/home/me/app/.cairo/bin/cairo-runtime", Args: []string{"serve", "--listen", ":8000"},
	}.Command(), " ")
	want := "run --rm -i -t --name cairo-x --user 1000:1000 -v /home/me/app:/app -w /app/sub " +
		"-v /home/me/app/.cairo/bin/cairo-runtime:/usr/local/bin/cairo:ro -p 127.0.0.1:8000:8000 " +
		"-e CAIRO_CONFIG=/app/cairo.yml -e DB_URL -- img serve --listen :8000"
	if got != want {
		t.Errorf("Command =\n%s\nwant\n%s", got, want)
	}
}

func TestWorkdirAndEnvNames(t *testing.T) {
	for cwd, want := range map[string]string{"/srv/app": "/app", "/srv/app/public/css": "/app/public/css", "/srv": "/app", "/srv/app2": "/app"} {
		if got := Workdir("/srv/app", cwd); got != want {
			t.Errorf("Workdir(%s) = %s, want %s", cwd, got, want)
		}
	}
	got := EnvNames([]byte("threads: ${T:-auto}\nhttp:\n  - listen: ${LISTEN}\n    x: ${T} $NOT ${1BAD}\n"))
	if !slices.Equal(got, []string{"LISTEN", "T"}) {
		t.Errorf("EnvNames = %v", got)
	}
	if a, b := Container("/srv/app"), Container("/srv/app/"); a != b || !strings.HasPrefix(a, "cairo-") || len(a) != 18 {
		t.Errorf("Container = %s and %s", a, b)
	}
}
