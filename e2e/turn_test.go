package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHeavyChecksTakeTurns(t *testing.T) {
	b := sandbox(t)
	b.env = append(b.env, "CI=")
	log := filepath.Join(b.home, "log")
	check := func(name string) string {
		return "min_version: 0.2.6\nchecks:\n  build:\n    run: echo in-" + name + " >> " + log + "; sleep 1; echo out-" + name + " >> " + log + "\n    heavy: true\npush: []\n"
	}
	b.write(".repokit.yml", strings.Replace(check("a"), "push:", "  more: {run: echo more-a >> "+log+", heavy: true}\npush:", 1))
	other := sandbox2(b, "other")
	other.write(".repokit.yml", check("b"))

	first := make(chan string)
	go func() {
		out, _ := b.run("repokit", "run")
		first <- out
	}()
	waitFor(t, log, "in-a")
	out := other.must("repokit", "run")
	other.says(out, "wait build  another heavy check is running: build in "+b.dir+" (PID ", "its turn came after", "repokit ok: build")
	b.silent(<-first, "wait build")
	if got, _ := os.ReadFile(log); string(got) != "in-a\nout-a\nin-b\nout-b\nmore-a\n" {
		t.Errorf("they ran at the same time, or the one that waited went last:\n%s", got)
	}

	// a check that calls repokit does not wait for itself, and CI does not wait
	b.write(".repokit.yml", "checks:\n  all: {run: repokit run build, heavy: true}\n  build: {run: \"true\", heavy: true}\npush: []\n")
	b.silent(b.must("repokit", "run", "all"), "wait")
}

// The check that starts it is not heavy, so nobody has the turn yet.
func TestAHeavyCheckWaitsUnderALightOne(t *testing.T) {
	b := sandbox(t)
	b.env = append(b.env, "CI=")
	log := filepath.Join(b.home, "log")
	b.write(".repokit.yml", "checks:\n  all: repokit run build\n  build: {run: echo in >> "+log+"; sleep 1; echo out >> "+log+", heavy: true}\npush: []\n")
	first := make(chan string)
	go func() {
		out, _ := b.run("repokit", "run", "all")
		first <- out
	}()
	waitFor(t, log, "in")
	b.must("repokit", "run", "all")
	<-first
	if got, _ := os.ReadFile(log); string(got) != "in\nout\nin\nout\n" {
		t.Errorf("they ran at the same time:\n%s", got)
	}
}

func TestATurnEndsWithItsProcess(t *testing.T) {
	b := sandbox(t)
	b.env = append(b.env, "CI=")
	log := filepath.Join(b.home, "log")
	b.write(".repokit.yml", "checks:\n  long: {run: echo in >> "+log+"; exec sleep 5, heavy: true}\n  next: {run: \"true\", heavy: true}\npush: []\n")
	cmd := exec.Command(filepath.Join(binDir, "repokit"), "run", "long")
	cmd.Dir, cmd.Env = b.dir, b.env
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, log, "in")
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	b.silent(b.must("repokit", "run", "next"), "wait")
}

func waitFor(t *testing.T, file, text string) {
	t.Helper()
	for range 200 {
		if b, _ := os.ReadFile(file); strings.Contains(string(b), text) {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("%s never had %q", file, text)
}
