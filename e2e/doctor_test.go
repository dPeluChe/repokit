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
	at := func(name string) string { return filepath.Join(b.home, name) }
	start := func(name, command string) (out chan string) {
		out = make(chan string, 1)
		go func() {
			_, _ = b.run("sh", "-c", "repokit "+command+" --yes > "+at(name)+" 2>&1")
			text, _ := os.ReadFile(at(name))
			out <- string(text)
		}()
		return out
	}
	// the one that holds the folder ends when the other one has said that it waits: a loaded machine changes nothing
	held := func(name string) string {
		return "echo in >> " + at(name) + "; for i in $(seq 400); do [ -f " + at(name+"-go") + " ] && break; sleep 0.05; done"
	}
	release := func(name string) {
		if err := os.WriteFile(at(name+"-go"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	b.commit("a.go", "package a\n", "x")
	// the lint calls repokit, which must not wait for the doctor that started it
	b.commit(".repokit.yml", "checks:\n  lint: "+held("planted")+"; repokit run fmt; gofmt -l .\n  fmt: \"true\"\n  look: '! ls | grep probe'\npush: []\n", "x")
	doctor := start("doctor", "doctor --lint")
	waitFor(t, at("planted"), "in")
	look := start("look", "run look")
	waitFor(t, at("look"), "wait look  `repokit doctor --lint` has broken files in this folder")
	release("planted")
	b.says(<-look, "repokit ok: look")
	b.silent(<-doctor, "wait ")

	// and the doctor waits for the checks, which can run side by side
	b.write(".repokit.yml", "checks:\n  lint: gofmt -l .\n  slow: "+held("reading")+"\n  fast: \"true\"\npush: []\n")
	slow := start("slow", "run slow")
	waitFor(t, at("reading"), "in")
	b.silent(b.must("repokit", "run", "fast"), "wait ")
	doctor = start("doctor-2", "doctor --lint")
	waitFor(t, at("doctor-2"), "wait doctor  a check is reading this folder")
	release("reading")
	b.says(<-doctor, "its turn came after")
	b.says(<-slow, "repokit ok: slow")
}

// A compiler is no lint, and a repo that has one is not without a check.
func TestDoctorLintNamesTheTypecheck(t *testing.T) {
	b := sandbox(t)
	b.commit("src/a.js", "let a = 1\n", "x")
	b.commit("src/a.ts", "let a = 1\n", "x")
	const lint = "checks:\n  lint: \"! grep -lE '= ;|debugger' src/*.js\"\n"
	b.commit(".repokit.yml", lint+"  typecheck: \"! grep -l '= ;' src/*.ts\"\n", "x")
	out := b.fails([]string{"ok    .js", "FAIL  .ts", "NOT linted", "`typecheck` does read them"}, "repokit", "doctor", "--lint")
	b.silent(out, "lint-<something>", "named none of them")
	b.write(".repokit.yml", lint+"  typecheck: ls src\n  test: \"! grep -l '= ;' src/*.ts\"\n")
	b.fails([]string{"FAIL  .ts", "lint-<something>"}, "repokit", "doctor", "--lint")
	if out := b.must("git", "status", "--porcelain"); out != " M .repokit.yml\n" {
		t.Errorf("left behind: %s", out)
	}
}

// Silence about a kind reads as a pass.
func TestDoctorLintNamesWhatIsOnlyInPublic(t *testing.T) {
	b := sandbox(t)
	b.commit("public/widget/v1.js", "let a = 1\n", "x")
	for _, f := range []string{"lib.min.js", "dist/bundle.js", "generated/client.js", ".hidden/x.js", "types.d.ts", "foo.test.js", "foo.spec.jsx", "tool.config.mjs"} {
		b.write("public/"+f, "let a = 1\n")
	}
	b.must("git", "add", "-f", ".")
	b.must("git", "commit", "-q", "-m", "x")
	b.commit(".repokit.yml", "checks: {lint: \"! grep -lE '= ;|debugger' src/*.ts\"}\n", "x")
	const note = "note  .js        not tried: in public/ (1), such as public/widget/v1.js"
	out := b.must("repokit", "doctor", "--lint")
	b.says(out, note, "nothing to prove")
	if n := strings.Count(out, "not tried"); n != 1 {
		t.Errorf("%d notes:\n%s", n, out)
	}
	b.commit("src/a.ts", "let a = 1\n", "x")
	b.commit("web/Public/a.vue", "<template></template>\n", "x")
	b.says(b.must("repokit", "doctor", "--lint"), note, "ok    .ts", "such as web/Public/a.vue")
	b.commit("src/b.js", "let a = 1\n", "x")
	b.silent(b.fails([]string{"FAIL  .js"}, "repokit", "doctor", "--lint"), "v1.js")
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
	b.fails([]string{"FAIL  hooks      git does not run repokit on pre-push"}, "repokit", "doctor")
	b.write(".repokit.yml", "checks: {lint: echo}\npush: [lint]\n")
	out := b.fails([]string{"FAIL  trust"}, "repokit", "doctor")
	repo, clone, _ := strings.Cut(out, "This clone,")
	_, repo, _ = strings.Cut(repo, "The repo,")
	b.says(repo, "ok    config")
	b.silent(repo, "FAIL")
	b.says(clone, "FAIL  trust", "FAIL  hooks")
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
