package e2e

import (
	"os"
	"path/filepath"
	"testing"
)

// `tsc && eslint`: the first tool fails on its own file and the second never runs.
func TestDoctorLintBehindAnotherTool(t *testing.T) {
	b := sandbox(t)
	b.commit("src/a.ts", "let a = 1\n", "x")
	b.commit("src/a.js", "let a = 1\n", "x")
	b.commit("src/a.mjs", "let a = 1\n", "x")
	b.commit(".repokit.yml", "checks: {lint: \"! grep -l '= ;' src/*.ts && ! grep -lE '= ;|debugger' src/*.js\"}\n", "x")
	b.silent(b.fails([]string{"ok    .js", ".ts", "FAIL  .mjs"}, "repokit", "doctor", "--lint"), "named none of them")
	if out := b.must("git", "status", "--porcelain", "--ignored"); out != "" {
		t.Errorf("left behind: %s", out)
	}
}

func TestDoctorLintTakesOutWhatTheLintCompiled(t *testing.T) {
	b := sandbox(t)
	b.commit(".gitignore", "*.js\n", "x")
	b.commit("src/a.ts", "let a = 1\n", "x")
	b.commit(".repokit.yml", "checks: {lint: \"for f in src/*.ts; do cp $f ${f%.ts}.js; n=$(basename $f .ts); mkdir -p out/$n; cp $f out/$n/index.js; cp $f out/${n}_min.js; done; echo > repokit_lint_probe_log.txt; echo > repokit_lint_probe_99-notes.txt; ! grep -lE '= ;|debugger' src/*.ts\"}\n", "x")
	b.write("old/repokit_lint_probe_9.js", "of another run\n")
	b.says(b.must("repokit", "doctor", "--lint"), "ok    .ts", "a build or a lint started by hand")
	want := "old/repokit_lint_probe_9.js\nout/a/index.js\nout/a_min.js\nrepokit_lint_probe_99-notes.txt\nrepokit_lint_probe_log.txt\nsrc/a.js\n"
	if got := b.must("git", "ls-files", "-o"); got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
	if b.has("out/repokit_lint_probe_0") {
		t.Error("it left an empty folder")
	}
}

func TestChecksWaitForDoctorLint(t *testing.T) {
	b := sandbox(t)
	log := filepath.Join(b.home, "log")
	b.commit("a.go", "package a\n", "x")
	// the lint calls repokit, which must not wait for the doctor that started it
	b.commit(".repokit.yml", "checks:\n  lint: echo planted >> "+log+"; sleep 1; repokit run fmt; gofmt -l .\n  fmt: \"true\"\n  look: '! ls | grep probe'\npush: []\n", "x")
	first := make(chan string)
	go func() {
		out, _ := b.run("repokit", "doctor", "--lint")
		first <- out
	}()
	waitFor(t, log, "planted")
	b.says(b.must("repokit", "run", "look"), "wait look  `repokit doctor --lint` has broken files in this folder", "repokit ok: look")
	b.silent(<-first, "wait ")

	// and the doctor waits for the checks, which can run side by side
	if err := os.Remove(log); err != nil {
		t.Fatal(err)
	}
	b.write(".repokit.yml", "checks:\n  lint: gofmt -l .\n  slow: echo in >> "+log+"; sleep 1\n  fast: \"true\"\npush: []\n")
	go func() {
		out, _ := b.run("repokit", "run", "slow")
		first <- out
	}()
	waitFor(t, log, "in")
	b.silent(b.must("repokit", "run", "fast"), "wait ")
	out, _ := b.run("repokit", "doctor", "--lint")
	b.says(out, "wait doctor  a check is reading this folder", "its turn came after")
	b.says(<-first, "repokit ok: slow")
}

func TestDoctorLintStrict(t *testing.T) {
	b := sandbox(t)
	b.commit("src/a.ts", "let a = 1\n", "x")
	b.commit("scripts/a.py", "a = 1\n", "x")
	b.commit(".repokit.yml", "checks: {lint: \"! grep -lE '= ;|debugger' src/*.ts\"}\n", "x")
	b.says(b.must("repokit", "doctor", "--lint"), "ok    .ts", ".py", "NOT linted, tried in scripts/")
	b.fails([]string{"FAIL  .py"}, "repokit", "doctor", "--lint", "--strict")
}
