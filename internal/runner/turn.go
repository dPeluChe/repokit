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

// longestInFolder is shorter: it is about one lint, and waiting for no reason stops a push.
const longestInFolder = 5 * time.Minute

const poll = 200 * time.Millisecond

// Turn waits until no other heavy command runs for this person on this machine. Two builds at a time
// take longer than one after the other. Without a lock the command runs as always.
func Turn(w io.Writer, root, name string) (done func()) {
	nothing := func() {}
	hosted := os.Getenv("CI") != "" && os.Getenv("RUNNER_ENVIRONMENT") != "self-hosted" // nobody else builds there
	if hosted || os.Getenv(inTurn) != "" {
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
	file := filepath.Join(dir, "turn")
	who, _ := os.ReadFile(file)
	f := hold(w, file, lock, longest, name, "another heavy one is running: "+string(who))
	if f == nil {
		return nothing
	}
	_ = f.Truncate(0)
	_, _ = f.WriteAt(fmt.Appendf(nil, "%s in %s (PID %d)", name, root, os.Getpid()), 0)
	return func() {
		_ = f.Close()             // it frees the lock, and so does the end of this process
		time.Sleep(poll + poll/4) // the next check of this run would take it before the one that waits looks
	}
}

// InTurn is the environment of a command that has the turn.
func InTurn(env []string) []string { return append(env, inTurn+"=1") }

// hold is nil when there is no lock to take, or when the other one has not ended after the longest wait.
func hold(w io.Writer, file string, take func(*os.File) bool, most time.Duration, name, why string) *os.File {
	f, err := os.OpenFile(file, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil
	}
	if take(f) {
		return f
	}
	start := time.Now()
	fmt.Fprintf(w, "wait %s  %s\n", name, why)
	for !take(f) {
		if time.Since(start) > most {
			_ = f.Close()
			fmt.Fprintf(w, "wait %s  it runs now: the other one has not ended in %s\n", name, seconds(time.Since(start)))
			return nil
		}
		time.Sleep(poll)
	}
	fmt.Fprintf(w, "wait %s  its turn came after %s\n", name, seconds(time.Since(start)))
	return f
}

// inFolder tells a repokit that a check starts that the one above it already has the folder.
const inFolder = "REPOKIT_IN_FOLDER"

// Env is for the command of a check. With no node_modules, `npx tsc` gets a package from the network that is not
// TypeScript, and runs it: there npm may not install.
func Env(root, command string) []string {
	env := append(gitx.CleanEnv(root), "NO_COLOR=1", inFolder+"=1")
	if _, missing := notInstalled(root, command); missing && os.Getenv("npm_config_yes") == "" {
		env = append(env, "npm_config_yes=false")
	}
	return env
}

// Alone waits until no check of repokit reads this folder, and holds the next ones: `doctor --lint` is about
// to put broken files in it.
func Alone(w io.Writer, root string) (done func()) {
	return folder(w, root, lock, "doctor", "a check is reading this folder")
}

func folder(w io.Writer, root string, take func(*os.File) bool, name, why string) (done func()) {
	nothing := func() {}
	if os.Getenv(inFolder) != "" {
		return nothing
	}
	file, err := gitx.Save(root, "repokit/folder", nil)
	if err != nil {
		return nothing
	}
	f := hold(w, file, take, longestInFolder, name, why)
	if f == nil {
		return nothing
	}
	return func() { _ = f.Close() }
}
