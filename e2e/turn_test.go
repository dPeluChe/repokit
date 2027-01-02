package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestHeavyChecksTakeTurns(t *testing.T) {
	b := sandbox(t)
	b.env = append(b.env, "CI=")
	log := filepath.Join(b.home, "log")
	check := func(name, hold string) string {
		return "min_version: 0.2.6\nchecks:\n  build:\n    run: echo in-" + name + " >> " + log + "; " + hold + "echo out-" + name + " >> " + log + "\n    heavy: true\npush: []\n"
	}
	b.write(".repokit.yml", strings.Replace(check("a", "for i in $(seq 600); do [ -e "+log+".go ] && break; sleep 0.05; done; "), "push:", "  more: {run: echo more-a >> "+log+", heavy: true}\npush:", 1))
	other := sandbox2(b, "other")
	other.write(".repokit.yml", check("b", ""))

	first := make(chan string)
	go func() {
		out, _ := b.run("repokit", "run")
		first <- out
	}()
	waitFor(t, log, "in-a")
	second := make(chan string)
	go func() {
		out, _ := other.run("sh", "-c", "repokit run --yes 2>&1 | tee "+log+".other")
		second <- out
	}()
	waitFor(t, log+".other", "wait build")
	b.write("../log.go", "") // the first one ends only now
	out := <-second
	other.says(out, "wait build  another heavy one is running: build in "+b.dir+" (PID ", "its turn came after", "repokit ok: build")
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
	cmd := exec.Command(filepath.Join(binDir, "repokit"), "run", "long", "--yes")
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

// Two checks that wait for each other pass only when both are running.
func TestChecksAtTheSameTime(t *testing.T) {
	b := sandbox(t)
	b.env = append(b.env, "CI=")
	log := filepath.Join(b.home, "log")
	meet := func(me, other string) string {
		return "{run: 'echo out-" + me + "; echo x > " + b.home + "/" + me + "; for i in $(seq 100); do test -f " + b.home + "/" + other + " && exit 0; sleep 0.05; done; exit 1'}"
	}
	config := "checks:\n  build: {run: 'echo build >> " + log + "', heavy: true}\n  lint: " + meet("lint", "test") + "\n  test: " + meet("test", "lint") + "\n"
	b.commit(".repokit.yml", config+"parallel: [lint, test]\n", "x")
	b.says(b.must("repokit", "run"), "repokit ok: lint ", ", test ", ", build ", " in total)")
	b.must("rm", b.home+"/lint", b.home+"/test")
	out := b.must("repokit", "gate", "HEAD")
	if l, te := strings.Index(out, "ok   lint"), strings.Index(out, "ok   test"); l < 0 || te < l {
		t.Errorf("not in the order of the config:\n%s", out)
	}

	b.write(".repokit.yml", "checks: {lint: 'echo bad lint; false', test: 'echo bad test; false', last: 'true'}\nparallel: [test, lint]\npush: []\n")
	out = b.fails([]string{"FAIL lint", "| bad lint", "FAIL test", "| bad test"}, "repokit", "run")
	if strings.Index(out, "bad lint") > strings.Index(out, "FAIL test") {
		t.Errorf("mixed output:\n%s", out)
	}
	b.write(".repokit.yml", "checks: {lint: 'true'}\nparallel: [lint, tset]\n")
	b.fails([]string{"tset"}, "repokit", "run")
}

// Any command takes the same turn, and looks the same from outside.
func TestTurnRunsACommand(t *testing.T) {
	b := sandbox(t)
	b.env = append(b.env, "CI=")
	log := filepath.Join(b.home, "log")
	b.write(".repokit.yml", "checks:\n  build: {run: echo in-check >> "+log+"; sleep 1; echo out-check >> "+log+", heavy: true}\n  inner: {run: repokit turn -- repokit run build, heavy: true}\npush: []\n")
	first := make(chan string)
	go func() {
		out, _ := b.run("repokit", "run", "build")
		first <- out
	}()
	waitFor(t, log, "in-check")
	out := b.must("repokit", "turn", "--", "sh", "-c", "echo turn >> "+log+"; echo its output", "secret-argument")
	b.says(out, "wait sh  another heavy one is running: build in "+b.dir, "its output")
	b.silent(out, "secret-argument")
	<-first
	if got, _ := os.ReadFile(log); string(got) != "in-check\nout-check\nturn\n" {
		t.Errorf("they ran at the same time:\n%s", got)
	}
	b.silent(b.must("repokit", "run", "inner"), "wait")

	for want, script := range map[int]string{7: "exit 7", 143: "kill -TERM $$"} {
		cmd := exec.Command(filepath.Join(binDir, "repokit"), "turn", "sh", "-c", script)
		cmd.Dir, cmd.Env = b.dir, b.env
		if said, _ := cmd.CombinedOutput(); cmd.ProcessState.ExitCode() != want || len(said) > 0 {
			t.Errorf("%q ended with %d and said %q", script, cmd.ProcessState.ExitCode(), said)
		}
	}
	b.says(b.must("repokit", "turn", "echo", "--help"), "--help")
	b.fails([]string{"not found"}, "repokit", "turn", "--", "no-such-command")
	b.fails([]string{"turn needs a command"}, "repokit", "turn", "--")
}

// make does not pass the signal on: what it started has to end too, and before the turn is free.
func TestTurnPassesTheSignal(t *testing.T) {
	b := sandbox(t)
	b.env = append(b.env, "CI=")
	log := filepath.Join(b.home, "log")
	b.write("build.sh", "trap 'sleep 1; echo told >> "+log+"; exit 3' TERM\necho in >> "+log+"\nwhile :; do sleep 0.1; done\n")
	b.write("Makefile", "app:\n\t@sh build.sh; true\n")
	cmd := exec.Command(filepath.Join(binDir, "repokit"), "turn", "--", "make", "app")
	cmd.Dir, cmd.Env = b.dir, b.env
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, log, "in")
	_ = cmd.Process.Signal(syscall.SIGTERM)
	b.says(b.must("repokit", "turn", "--", "sh", "-c", "echo next >> "+log), "wait sh")
	_ = cmd.Wait()
	if got, _ := os.ReadFile(log); string(got) != "in\ntold\nnext\n" || cmd.ProcessState.ExitCode() == 0 {
		t.Errorf("exit %d:\n%s", cmd.ProcessState.ExitCode(), got)
	}
}

// A runner on the machine of a person shares it; one that GitHub gives does not.
func TestOnlyASelfHostedRunnerWaits(t *testing.T) {
	b := sandbox(t)
	log := filepath.Join(b.home, "log")
	b.env = append(b.env, "CI=")
	cmd := exec.Command(filepath.Join(binDir, "repokit"), "turn", "sh", "-c", "echo in >> "+log+"; exec sleep 3")
	cmd.Dir, cmd.Env = b.dir, b.env
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Wait() }()
	waitFor(t, log, "in")
	b.env = append(b.env, "CI=true", "RUNNER_ENVIRONMENT=github-hosted")
	b.silent(b.must("repokit", "turn", "true"), "wait")
	b.env = append(b.env, "RUNNER_ENVIRONMENT=self-hosted")
	b.says(b.must("repokit", "turn", "true"), "wait true  another heavy one")
}

func waitFor(t *testing.T, file, text string) {
	t.Helper()
	for range 800 {
		if b, _ := os.ReadFile(file); strings.Contains(string(b), text) {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("%s never had %q", file, text)
}
