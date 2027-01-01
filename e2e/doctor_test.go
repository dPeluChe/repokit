package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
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

func TestDoctor(t *testing.T) {
	b := sandbox(t)
	b.commit("a.txt", "x\n", "x")
	b.says(b.must("repokit", "doctor"), "a planted token was blocked", "a planted .env was blocked", "without the agent signature", "failing check was stopped")
	b.must("git", "config", "--global", "protocol.file.allow", "never") // it is about real remotes, not about this probe
	b.says(b.must("repokit", "doctor"), "failing check was stopped")
	b.must("git", "config", "hook.repokit-pre-push.enabled", "false")
	b.fails([]string{"does not run repokit on pre-push"}, "repokit", "doctor")
	b.must("repokit", "uninstall")
	b.fails([]string{"not registered"}, "repokit", "doctor")
}

func TestDoctorLint(t *testing.T) {
	b := sandbox(t)
	// a "linter" that only opens .js files
	b.commit(".repokit.yml", "checks: {lint: 'for f in src/*.js; do grep -q \"= ;\" $f && echo \"$f:1:1: error: syntax\" && exit 1; done; true'}\n", "x")
	b.commit("src/a.js", "let a = 1\n", "x")
	b.commit("src/a.ts", "let a = 1\n", "x")
	b.fails([]string{"note  .js", "unless it stops at the first error", "FAIL  .ts", "NOT linted"}, "repokit", "doctor", "--lint")
	if out := b.must("git", "status", "--porcelain"); out != "" {
		t.Errorf("left behind: %s", out)
	}
}

func TestDoctorLintWantsRulesToo(t *testing.T) {
	b := sandbox(t)
	b.commit("scripts/a.mjs", "let a = 1\n", "x")
	b.commit("src/a.ts", "let a = 1\n", "x")
	// like ESLint without a config for .mjs: it reads them all, and its rules are for .ts
	b.commit("lint.sh", "grep -l '= ;' */*.*s\ngrep -l debugger src/*.ts\nexit 1\n", "x")
	b.commit(".repokit.yml", "checks: {lint: sh lint.sh}\n", "x")
	b.says(b.must("repokit", "doctor", "--lint"), "ok    .ts", "note  .mjs       only the syntax: in scripts/")
	b.write("lint.sh", "grep -lE '= ;|debugger' */*.*s\nexit 1\n")
	b.says(b.must("repokit", "doctor", "--lint"), "ok    .mjs")
	b.must("git", "restore", "lint.sh")
	if out := b.must("git", "status", "--porcelain"); out != "" {
		t.Errorf("left behind: %s", out)
	}
}

func TestDoctorLintGoSwiftAndShell(t *testing.T) {
	b := sandbox(t)
	b.commit(".repokit.yml", "checks:\n  lint: gofmt -l .\n  lint-sh: git ls-files -z '*.sh' | xargs -0 -n1 sh -n\n", "x")
	b.commit("a.go", "package a\n", "x")
	b.commit("scripts/a.sh", "echo a\n", "x")
	b.commit("App/A.swift", "let a = 1\n", "x")
	index := b.read(".git/index")
	b.fails([]string{"ok    .go", "ok    .sh", "FAIL  .swift", "App/"}, "repokit", "doctor", "--lint")
	if b.read(".git/index") != index || b.must("git", "status", "--porcelain") != "" {
		t.Error("doctor --lint left something behind")
	}
	b.write("web.sh", "echo a\n")
	b.write(".repokit.yml", "checks: {lint: gofmt -l .}\n")
	b.must("rm", "-r", "App")
	for i := range 20 {
		b.write(fmt.Sprintf("p%d.go", i), "package a\n")
	}
	b.must("git", "add", ".")
	b.says(b.must("repokit", "doctor", "--lint"), "ok    .go", "note  .sh", "NOT linted", "2 files, only helpers or a small part")

	b.write("repokit_lint_probe_0.go", "package mine\n")
	b.fails([]string{"repokit_lint_probe_0.go is already there"}, "repokit", "doctor", "--lint")
	b.says(b.read("repokit_lint_probe_0.go"), "package mine")
	b.must("rm", "repokit_lint_probe_0.go")

	b.write(".repokit.yml", "checks: {lint: 'echo no node_modules here; exit 3'}\n")
	b.fails([]string{"FAIL  .go", "named none of them", "| no node_modules here"}, "repokit", "doctor", "--lint")

	b.write(".repokit.yml", "checks: {lint: git ls-files}\n") // it names every file and reads none
	b.fails([]string{"FAIL  .go"}, "repokit", "doctor", "--lint")
}

func TestDoctorLintByAnotherName(t *testing.T) {
	b := sandbox(t)
	for _, f := range []string{"a.sh", "b.sh", "c.sh"} {
		b.commit("bin/"+f, "echo 1\n", "x")
	}
	const config = "checks:\n  lint: 'true'\n  NAME: {run: \"for f in $(git ls-files '*.sh'); do sh -n $f || exit 1; done\", when: '**/*.sh'}\n"
	b.write(".repokit.yml", strings.Replace(config, "NAME", "scripts", 1))
	b.fails([]string{"FAIL  .sh", "name it `lint-<something>`"}, "repokit", "doctor", "--lint")
	b.write(".repokit.yml", strings.Replace(config, "NAME", "lint-scripts", 1))
	b.says(b.must("repokit", "doctor", "--lint"), "ok    .sh")
}

func TestDoctorLintInASparseCheckout(t *testing.T) {
	b := sandbox(t)
	b.commit(".repokit.yml", "checks: {lint: gofmt -l .}\n", "x")
	b.commit("api/a.go", "package a\n", "x")
	b.commit("web/b.go", "package b\n", "x")
	b.must("git", "sparse-checkout", "set", "web")
	b.says(b.must("repokit", "doctor", "--lint"), "ok    .go", "web/")
}
