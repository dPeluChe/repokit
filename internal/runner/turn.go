package runner

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// inTurn tells a repokit that a check starts that it must not wait for the check that started it.
const inTurn = "REPOKIT_IN_TURN"

// longest is the most a check waits: one that started repokit with a clean environment would wait for itself.
const longest = 30 * time.Minute

const poll = 200 * time.Millisecond

// turn waits until no other heavy check runs for this person on this machine. Two builds at a time
// take longer than one after the other. Without a lock the check runs as always.
func turn(w io.Writer, root, name string) (done func()) {
	nothing := func() {}
	if os.Getenv("CI") != "" || os.Getenv(inTurn) != "" {
		return nothing
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return nothing
	}
	dir := filepath.Join(cache, "repokit")
	if os.MkdirAll(dir, 0o700) != nil {
		return nothing
	}
	f, err := os.OpenFile(filepath.Join(dir, "turn"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nothing
	}
	if !lock(f) {
		who, _ := os.ReadFile(f.Name())
		start := time.Now()
		fmt.Fprintf(w, "wait %s  another heavy check is running: %s\n", name, who)
		for !lock(f) {
			if time.Since(start) > longest {
				_ = f.Close()
				fmt.Fprintf(w, "wait %s  it runs now: the other one has not ended in %s\n", name, seconds(time.Since(start)))
				return nothing
			}
			time.Sleep(poll)
		}
		fmt.Fprintf(w, "wait %s  its turn came after %s\n", name, seconds(time.Since(start)))
	}
	_ = f.Truncate(0)
	_, _ = f.WriteAt(fmt.Appendf(nil, "%s in %s (PID %d)", name, root, os.Getpid()), 0)
	return func() {
		_ = f.Close()             // it frees the lock, and so does the end of this process
		time.Sleep(poll + poll/4) // the next check of this run would take it before the one that waits looks
	}
}
