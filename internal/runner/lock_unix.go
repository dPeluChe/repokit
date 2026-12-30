//go:build unix

package runner

import (
	"os"
	"syscall"
)

// lock is false when another process has it.
func lock(f *os.File) bool {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil
}
