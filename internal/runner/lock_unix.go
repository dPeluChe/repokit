//go:build unix

package runner

import (
	"errors"
	"os"
	"syscall"
)

// lock is false when another process has it. A disk without locks lets everybody in.
func lock(f *os.File) bool { return flock(f, syscall.LOCK_EX) }

// share is false when another process has the lock for itself alone.
func share(f *os.File) bool { return flock(f, syscall.LOCK_SH) }

func flock(f *os.File, how int) bool {
	return !errors.Is(syscall.Flock(int(f.Fd()), how|syscall.LOCK_NB), syscall.EWOULDBLOCK)
}
