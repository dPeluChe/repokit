package runner

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/dPeluChe/repokit/internal/gitx"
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
	who := func() string {
		b, _ := os.ReadFile(f.Name())
		return "another heavy check is running: " + string(b)
	}
	if !wait(w, f, lock, name, who) {
		return nothing
	}
	_ = f.Truncate(0)
	_, _ = f.WriteAt(fmt.Appendf(nil, "%s in %s (PID %d)", name, root, os.Getpid()), 0)
	return func() {
		_ = f.Close()             // it frees the lock, and so does the end of this process
		time.Sleep(poll + poll/4) // the next check of this run would take it before the one that waits looks
	}
}

// wait is false when the other one has not ended after the longest wait: then nobody holds f.
func wait(w io.Writer, f *os.File, take func(*os.File) bool, name string, why func() string) bool {
	if take(f) {
		return true
	}
	start := time.Now()
	fmt.Fprintf(w, "wait %s  %s\n", name, why())
	for !take(f) {
		if time.Since(start) > longest {
			_ = f.Close()
			fmt.Fprintf(w, "wait %s  it runs now: the other one has not ended in %s\n", name, seconds(time.Since(start)))
			return false
		}
		time.Sleep(poll)
	}
	fmt.Fprintf(w, "wait %s  its turn came after %s\n", name, seconds(time.Since(start)))
	return true
}

// inFolder tells a repokit that a check starts that the one above it already has the folder.
const inFolder = "REPOKIT_IN_FOLDER"

// Alone waits until no check of repokit reads this folder, and holds the next ones: `doctor --lint` is about
// to put broken files in it. env is for the commands it runs meanwhile.
func Alone(w io.Writer, root string) (env string, done func()) {
	return inFolder + "=1", folder(w, root, lock, "doctor", "a check is reading this folder")
}

func folder(w io.Writer, root string, take func(*os.File) bool, name, why string) (done func()) {
	nothing := func() {}
	if os.Getenv(inFolder) != "" {
		return nothing
	}
	p, err := gitx.Path(root, "repokit/folder")
	if err != nil || os.MkdirAll(filepath.Dir(p), 0o755) != nil {
		return nothing
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil || !wait(w, f, take, name, func() string { return why }) {
		return nothing
	}
	return func() { _ = f.Close() }
}
