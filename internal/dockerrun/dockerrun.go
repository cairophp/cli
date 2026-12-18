// Package dockerrun runs the Cairo runtime in Docker, where the machine
// cannot run it itself (macOS, Windows): the app's directory is the
// container's /app, the ports of its servers are published, and the
// environment that cairo.yml names is passed on.
package dockerrun

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/cairophp/cairo/config"
)

// Container is the name of the container that serves the app in dir, so
// that the other commands find it.
func Container(dir string) string {
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	sum := sha256.Sum256([]byte(filepath.Clean(dir)))
	return "cairo-" + hex.EncodeToString(sum[:6])
}

// Run is a docker run of the runtime.
type Run struct {
	Image   string
	Dir     string   // the app's directory, /app in the container
	Workdir string   // the directory in the container the command runs in
	User    string   // uid:gid, so that what the command writes is the user's
	Name    string   // the container's name; none for a one-off command
	TTY     bool     // standard input is a terminal
	Publish []string // -p values
	Env     []string // NAME (its value is the CLI's) or NAME=value
	Binary  string   // a runtime built for the app, mounted over the image's
	Args    []string // the runtime's arguments
}

// Command is the docker command line, without "docker".
func (r Run) Command() []string {
	cmd := []string{"run", "--rm", "-i"}
	if r.TTY {
		cmd = append(cmd, "-t")
	}
	if r.Name != "" {
		cmd = append(cmd, "--name", r.Name)
	}
	if r.User != "" {
		cmd = append(cmd, "--user", r.User)
	}
	workdir := r.Workdir
	if workdir == "" {
		workdir = "/app"
	}
	cmd = append(cmd, "-v", r.Dir+":/app", "-w", workdir)
	if r.Binary != "" {
		cmd = append(cmd, "-v", r.Binary+":/usr/local/bin/cairo:ro")
	}
	for _, p := range r.Publish {
		cmd = append(cmd, "-p", p)
	}
	for _, e := range r.Env {
		cmd = append(cmd, "-e", e)
	}
	// "--" ends docker's flags: an image is never read as one.
	cmd = append(cmd, "--", r.Image)
	return append(cmd, r.Args...)
}

// Workdir is the directory in the container that is cwd on the machine,
// for an app in dir: /app, or a directory below it.
func Workdir(dir, cwd string) string {
	rel, err := filepath.Rel(dir, cwd)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "/app"
	}
	return path.Join("/app", filepath.ToSlash(rel))
}

// Served is what serving the app in a container needs: the ports to
// publish, and the address the first HTTP server listens on in there when
// the file's would not be reachable from outside ("" when it is).
type Served struct {
	Publish  []string
	Listen   string
	Warnings []string
}

// Ports reads the servers' addresses of cairo.yml. A server on the loopback
// address of the container could not be reached from the machine: the
// first HTTP server listens on all of the container's addresses instead
// (cairo serve --listen), published on the machine's loopback, so it stays
// as private as the file meant it.
func Ports(f *config.File) Served {
	var s Served
	add := func(kind string, i int, listen string) {
		host, port, err := net.SplitHostPort(listen)
		if err != nil {
			s.Warnings = append(s.Warnings, fmt.Sprintf("%s[%d].listen %q: not host:port, not published", kind, i, listen))
			return
		}
		if _, err := strconv.Atoi(port); err != nil {
			s.Warnings = append(s.Warnings, fmt.Sprintf("%s[%d].listen %q: a named port, not published", kind, i, listen))
			return
		}
		switch {
		case host == "" || host == "0.0.0.0" || host == "::":
			s.Publish = append(s.Publish, port+":"+port)
		case loopback(host) && kind == "http" && i == 0:
			s.Listen = ":" + port
			s.Publish = append(s.Publish, "127.0.0.1:"+port+":"+port)
		case loopback(host):
			s.Warnings = append(s.Warnings, fmt.Sprintf("%s[%d] listens on %s, which is the container's own: listen on :%s to reach it", kind, i, listen, port))
		default:
			s.Publish = append(s.Publish, port+":"+port)
			s.Warnings = append(s.Warnings, fmt.Sprintf("%s[%d] listens on %s, which the container does not have", kind, i, host))
		}
	}
	for i, h := range f.HTTP {
		add("http", i, h.Listen)
	}
	for i, g := range f.GRPC {
		add("grpc", i, g.Listen)
	}
	return s
}

func loopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

var envRef = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)(:-[^}]*)?\}`)

// EnvNames are the variables cairo.yml's text names (${NAME}), which the
// runtime in the container expands again and needs from the machine's
// environment.
func EnvNames(yml []byte) []string {
	var names []string
	for _, m := range envRef.FindAllSubmatch(yml, -1) {
		n := string(m[1])
		if !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	return names
}
