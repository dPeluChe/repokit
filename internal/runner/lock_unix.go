//go:build unix

package runner

import (
	"errors"
	"os"
	"syscall"
)

// lock is false when another process has it. A disk without locks lets everybody in.
func lock(f *os.File) bool {
	return !errors.Is(syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB), syscall.EWOULDBLOCK)
}
