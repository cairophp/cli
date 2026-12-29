package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os/exec"
	"time"

	"github.com/cairophp/cairo/admin"
	"github.com/cairophp/cli/internal/dockerrun"
	"github.com/cairophp/cli/internal/store"
)

// server is the admin API of the app's running server: its socket on this
// machine, or the runtime's own cairo admin in the app's container.
type server interface {
	Info(ctx context.Context) (admin.Info, error)
	Stats(ctx context.Context) (admin.Stats, error)
	post(ctx context.Context, what string) error
	Logs(ctx context.Context, follow bool, w io.Writer) error
}

func serverOf(p *project) (server, error) {
	if !store.Native() {
		return container(dockerrun.Container(p.dir)), nil
	}
	path := admin.Socket(p.dir)
	if s := p.file.Admin.Socket; s != nil {
		if !s.On {
			return nil, errors.New("cairo.yml turns the admin API off (admin.socket: false)")
		}
		if s.Value != "" && s.Value != "auto" {
			path = s.Value
		}
	}
	if err := checkSocket(path); errors.Is(err, fs.ErrNotExist) {
		return nil, notRunning(err)
	} else if err != nil {
		return nil, err
	}
	return socket{admin.Dial(path), path}, nil
}

type socket struct {
	*admin.Client
	path string
}

func (s socket) post(ctx context.Context, what string) error {
	var err error
	switch what {
	case "reload":
		err = s.Reload(ctx)
	case "drain":
		err = s.Drain(ctx)
	default:
		err = s.Stop(ctx)
	}
	return err
}

// container runs cairo admin in the container that cairo serve named.
type container string

func (c container) exec(ctx context.Context, w io.Writer, args ...string) error {
	cmd := exec.CommandContext(ctx, "docker", append([]string{"exec", "-w", "/app", string(c), "cairo", "admin"}, args...)...)
	var errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = w, &errb
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("the app's container %s: %s", c, bytes.TrimSpace(errb.Bytes()))
	}
	return nil
}

func (c container) json(ctx context.Context, what string, v any) error {
	var out bytes.Buffer
	if err := c.exec(ctx, &out, what); err != nil {
		return err
	}
	return json.Unmarshal(out.Bytes(), v)
}

func (c container) Info(ctx context.Context) (i admin.Info, err error) {
	return i, c.json(ctx, "info", &i)
}

func (c container) Stats(ctx context.Context) (s admin.Stats, err error) {
	return s, c.json(ctx, "stats", &s)
}

func (c container) post(ctx context.Context, what string) error {
	return c.exec(ctx, io.Discard, what)
}

func (c container) Logs(ctx context.Context, follow bool, w io.Writer) error {
	if follow {
		return c.exec(ctx, w, "logs", "-f")
	}
	return c.exec(ctx, w, "logs")
}

// notRunning says that nothing answered, which is most often a server
// that is not running.
func notRunning(err error) error {
	return fmt.Errorf("the app's server does not answer; is it running (cairo run, cairo serve)? %w", err)
}

func statusCommand(ctx context.Context, c *cli, args []string) error {
	s, err := adminOf(args)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	info, err := s.Info(ctx)
	if err != nil {
		return notRunning(err)
	}
	stats, err := s.Stats(ctx)
	if err != nil {
		return notRunning(err)
	}
	printStatus(c.out, info, stats)
	return nil
}

func printStatus(w io.Writer, info admin.Info, s admin.Stats) {
	fmt.Fprintf(w, "Cairo %s on PHP %s, pid %d, up %s\n", bare(info.Version), info.PHP, info.PID, time.Since(info.Started).Round(time.Second))
	fmt.Fprintf(w, "App      %s (%s mode), %s\n", info.Dir, info.Mode, info.Entry)
	for _, srv := range info.Servers {
		fmt.Fprintf(w, "Server   %s on %s\n", srv.Kind, srv.Listen)
	}
	fmt.Fprintf(w, "Threads  %d (%d running PHP), %d offload; %d requests in flight\n", s.Threads, s.Busy, s.OffloadThreads, s.InFlight)
	fmt.Fprintf(w, "Since    start: %d threads restarted, %d recycled, %d reloads\n", s.Restarts, s.Recycled, s.Reloads)
}

// adminPost is reload, drain or stop.
func adminPost(what string) command {
	return func(ctx context.Context, c *cli, args []string) error {
		s, err := adminOf(args)
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		if err := s.post(ctx, what); err != nil {
			return notRunning(err)
		}
		fmt.Fprintln(c.out, map[string]string{"reload": "Reloaded", "drain": "Draining: the server no longer says it is ready", "stop": "Stopping"}[what])
		return nil
	}
}

func logsCommand(ctx context.Context, c *cli, args []string) error {
	fs := flag.NewFlagSet("logs", flag.ContinueOnError)
	follow := fs.Bool("f", false, "go on with the new lines")
	if err := fs.Parse(args); err != nil {
		return err
	}
	s, err := adminOf(fs.Args())
	if err != nil {
		return err
	}
	if err := s.Logs(ctx, *follow, terminalSafe(c.out)); err != nil && ctx.Err() == nil {
		return notRunning(err)
	}
	return nil
}

func adminOf(args []string) (server, error) {
	if len(args) > 0 {
		return nil, fmt.Errorf("no argument expected: %q", args[0])
	}
	p, err := findProject()
	if err != nil {
		return nil, err
	}
	return serverOf(p)
}
