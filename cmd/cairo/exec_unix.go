//go:build unix

package main

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// start runs the program at path: in place of the CLI, or as a child that
// the CLI waits for when wait is set.
func start(path string, argv, env []string, wait bool) error {
	if !wait {
		return syscall.Exec(path, argv, env)
	}
	cmd := exec.Command(path, argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr, cmd.Env = os.Stdin, os.Stdout, os.Stderr, env
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exitError(exit.ExitCode())
	}
	return err
}
