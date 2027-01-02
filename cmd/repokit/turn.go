package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/dPeluChe/repokit/internal/runner"
)

// exitCode ends repokit with the code of the command it ran, and says nothing of its own.
type exitCode int

func (e exitCode) Error() string { return fmt.Sprintf("exit status %d", int(e)) }

// goodbye is what the processes that were told to stop get to do it, before the turn is free.
const goodbye = 10 * time.Second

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
	told, ended := make(chan []int), make(chan struct{})
	go func() {
		var all []int
		for {
			select {
			case s := <-stop:
				if s == os.Interrupt { // Ctrl-C already reaches every one of them
					continue
				}
				family := append([]int{cmd.Process.Pid}, below(cmd.Process.Pid)...) // make does not tell the compiler it started
				for _, pid := range family {
					_ = syscall.Kill(pid, s.(syscall.Signal))
				}
				all = append(all, family...)
			case <-ended:
				told <- all
				return
			}
		}
	}()
	err = cmd.Wait()
	close(ended)
	left := <-told
	for until := time.Now().Add(goodbye); len(left) > 0 && time.Now().Before(until); time.Sleep(50 * time.Millisecond) {
		left = slices.DeleteFunc(left, func(pid int) bool { return syscall.Kill(pid, 0) != nil })
	}
	var failed *exec.ExitError
	if !errors.As(err, &failed) {
		return err
	}
	if by, ok := failed.Sys().(syscall.WaitStatus); ok && by.Signaled() {
		return exitCode(128 + int(by.Signal()))
	}
	return exitCode(failed.ExitCode())
}

// below are the processes that one started, and the ones that those started.
func below(pid int) (all []int) {
	out, err := exec.Command("ps", "-A", "-o", "pid=", "-o", "ppid=").Output()
	if err != nil {
		return nil
	}
	children := map[int][]int{}
	for l := range strings.Lines(string(out)) {
		var child, parent int
		if n, _ := fmt.Sscan(l, &child, &parent); n == 2 {
			children[parent] = append(children[parent], child)
		}
	}
	for next := children[pid]; len(next) > 0; next = next[1:] {
		all = append(all, next[0])
		next = append(next, children[next[0]]...)
	}
	return all
}
