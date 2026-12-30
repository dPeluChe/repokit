//go:build unix

package runner

import (
	"errors"
	"os"
	"syscall"
)

// lock is false when another process has it, or when this disk has no locks.
func lock(f *os.File, wait bool) bool {
	how := syscall.LOCK_EX
	if !wait {
		how |= syscall.LOCK_NB
	}
	for {
		if err := syscall.Flock(int(f.Fd()), how); !errors.Is(err, syscall.EINTR) {
			return err == nil
		}
	}
}
