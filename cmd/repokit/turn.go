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

// exitCode ends repokit with this code, and says nothing of its own.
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
	if _, err := exec.LookPath(args[0]); err != nil {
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

	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr, cmd.Env = os.Stdin, os.Stdout, os.Stderr, runner.InTurn(os.Environ())
	stop := make(chan os.Signal, 4)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	if err := cmd.Start(); err != nil {
		return err
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	var left []int // told to stop
	for running := true; running; {
		select {
		case s := <-stop:
			if s == os.Interrupt { // Ctrl-C already reaches every one of them
				continue
			}
			told := family(cmd.Process.Pid) // make does not tell the compiler it started
			for _, pid := range told {
				_ = syscall.Kill(pid, s.(syscall.Signal))
			}
			left = append(left, told...)
		case err = <-ended:
			running = false
		}
	}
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

// family is a process, the ones that it started, and the ones that those started.
func family(pid int) []int {
	all := []int{pid}
	out, err := exec.Command("ps", "-A", "-o", "pid=", "-o", "ppid=").Output()
	if err != nil {
		return all
	}
	children := map[int][]int{}
	for l := range strings.Lines(string(out)) {
		var child, parent int
		if n, _ := fmt.Sscan(l, &child, &parent); n == 2 {
			children[parent] = append(children[parent], child)
		}
	}
	for i := 0; i < len(all); i++ {
		all = append(all, children[all[i]]...)
	}
	return all
}
