package main

import (
	"errors"
	"os"
	"os/exec"
	"os/signal"
)

// start runs the program at path as a child and waits for it: Windows has
// no exec. The console gives Ctrl+C to the child too, so the CLI ignores
// it and ends with the child's status.
func start(path string, argv, env []string, wait bool) error {
	cmd := exec.Command(path, argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr, cmd.Env = os.Stdin, os.Stdout, os.Stderr, env
	signal.Ignore(os.Interrupt)
	defer signal.Reset(os.Interrupt)
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exitError(exit.ExitCode())
	}
	return err
}
