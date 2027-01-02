package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"syscall"

	"github.com/dPeluChe/repokit/internal/runner"
)

// exitCode ends repokit with the code of the command it ran, and says nothing of its own.
type exitCode int

func (e exitCode) Error() string { return fmt.Sprintf("exit status %d", int(e)) }

var plainWord = regexp.MustCompile(`^[a-z][\w:-]{0,30}$`)

// turn runs a command when no other heavy one is running, with its own input, output and exit code.
func turn(args []string) error {
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	if len(args) == 0 {
		return errors.New("turn needs a command: `repokit turn -- make build`")
	}
	path, err := exec.LookPath(args[0])
	if err != nil {
		fmt.Fprintln(os.Stderr, "repokit:", err)
		return exitCode(127)
	}
	name := filepath.Base(args[0]) // the others that wait read it: an argument can be a secret
	if len(args) > 1 && plainWord.MatchString(args[1]) {
		name += " " + args[1]
	}
	here, err := os.Getwd()
	if err != nil {
		return err
	}
	done := runner.Turn(os.Stderr, here, name)
	defer done()

	cmd := exec.Command(path, args[1:]...)
	cmd.Args[0] = args[0]
	cmd.Stdin, cmd.Stdout, cmd.Stderr, cmd.Env = os.Stdin, os.Stdout, os.Stderr, runner.InTurn(os.Environ())
	stop := make(chan os.Signal, 4)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { // the turn is over when the command is, so repokit ends after it
		for s := range stop {
			if s != os.Interrupt { // Ctrl-C already reaches both
				_ = cmd.Process.Signal(s)
			}
		}
	}()
	err = cmd.Wait()
	var ended *exec.ExitError
	if !errors.As(err, &ended) {
		return err
	}
	if by, ok := ended.Sys().(syscall.WaitStatus); ok && by.Signaled() {
		return exitCode(128 + int(by.Signal()))
	}
	return exitCode(ended.ExitCode())
}
