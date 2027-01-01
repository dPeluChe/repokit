package e2e

import (
	"strings"
	"testing"
)

// A branch cannot turn off the rule that reviews it.
func TestGateKeepsTheBarOfTheBase(t *testing.T) {
	b := sandbox(t)
	b.write(".repokit.yml", "checks:\n  lint: true\n  test: true\npush: []\n")
	b.must("git", "add", "-A")
	b.remote()
	b.must("git", "switch", "-qc", "work")
	out := b.commit(".repokit.yml", "checks:\n  lint: true\npush: []\noff: [lowered-bar]\n", "x")
	b.says(out, "note lowered-bar", "rule lowered-bar turned off")
	b.commit("a.ts", "// @ts-ignore\nf()\n", "y")
	b.fails([]string{"BLOCKED lowered-bar", "rule lowered-bar turned off", "check test removed", "a.ts:1  suppression", "FAIL"}, "repokit", "gate")

	// once it is agreed on the main branch, the rule is off
	b.must("git", "switch", "-q", "main")
	b.must("git", "merge", "-q", "work")
	b.must("git", "push", "-q", "origin", "main")
	b.must("git", "switch", "-qc", "next")
	b.commit("b.ts", "// @ts-ignore\nf()\n", "z")
	b.silent(b.must("repokit", "gate"), "lowered-bar")
}

func TestGateKeepsTheBarOfABaseItCannotRead(t *testing.T) {
	b := sandbox(t)
	b.remote()
	b.write(".repokit.yml", "checks:\n  lint: true\npush: []\nmin_version: 99.0.0\n")
	b.must("git", "add", "-A")
	b.must("git", "commit", "-qnm", "from a newer repokit")
	b.must("git", "switch", "-qc", "work")
	b.write(".repokit.yml", "checks:\n  lint: true\npush: []\noff: [lowered-bar]\n")
	b.commit("a.ts", "// @ts-ignore\nf()\n", "x")
	b.fails([]string{"BLOCKED lowered-bar", "a.ts:1  suppression", "rule lowered-bar turned off"}, "repokit", "gate", "main")
}

func TestGateTakesTheOffOfANewConfig(t *testing.T) {
	b := sandbox(t)
	b.remote()
	b.must("git", "switch", "-qc", "work")
	b.commit(".repokit.yml", "checks:\n  lint: true\npush: []\noff: [lowered-bar]\n", "x")
	b.commit("a.ts", "// @ts-ignore\nf()\n", "y")
	b.silent(b.must("repokit", "gate"), "lowered-bar")
}

func TestGateReadsWhatAttributesHide(t *testing.T) {
	b := sandbox(t)
	b.remote()
	b.must("git", "switch", "-qc", "work")
	b.commit(".gitattributes", "*.ts binary\n", "x")
	b.write("a.ts", "// @ts-ignore\nf()\n")
	b.must("git", "add", "-A")
	b.says(b.must("git", "commit", "-m", "y"), "note lowered-bar", "a.ts:1  suppression")
	b.fails([]string{"BLOCKED lowered-bar", "a.ts:1  suppression"}, "repokit", "gate")
}

func TestGateSaysThatNoCheckRan(t *testing.T) {
	b := sandbox(t)
	b.remote()
	b.must("git", "switch", "-qc", "work")
	b.commit("a.ts", "f()\n", "x")
	const none = "RULES ONLY  they pass, but nothing was built, linted or tested"
	need := []string{"BLOCKED checks", "--require-checks", "FAIL\n"}
	b.silent(b.must("repokit", "gate"), "PASS")
	b.says(b.must("repokit", "gate"), none)
	b.fails(need, "repokit", "gate", "--require-checks")
	b.commit(".repokit.yml", "checks: {}\n", "x")
	b.says(b.must("repokit", "gate"), none)
	b.fails(need, "repokit", "gate", "--require-checks")
	b.commit(".repokit.yml", "checks:\n  web:\n    run: \"true\"\n    when: \"web/**\"\n", "x")
	b.says(b.must("repokit", "gate", "--require-checks"), "skip web", "PASS  the rules only: no check ran\n")
	b.commit(".repokit.yml", "checks:\n  lint: \"true\"\npush: []\n", "x")
	if out := b.must("repokit", "gate"); !strings.HasSuffix(out, "\nPASS\n") {
		t.Errorf("a gate with checks ends in PASS:\n%s", out)
	}
	b.says(b.must("repokit", "gate", "--rules"), "PASS  the rules only: no check ran\n")
}

func TestGateNamesAnAllowThatCoversNothing(t *testing.T) {
	b := sandbox(t)
	b.remote()
	b.must("git", "switch", "-qc", "work")
	entry := func(rule, files string) string {
		return "  - {rule: " + rule + ", files: \"" + files + "\", until: 2099-01-01, why: x}\n"
	}
	b.commit(".repokit.yml", "allow:\n"+entry("supression", "a/**")+entry("any", "a/[")+entry("any", "b/"), "x")
	out := b.must("repokit", "gate")
	b.says(out, "note lowered-bar  these `allow` entries cover nothing", "rule: supression", "files: a/[")
	b.silent(out, "b/")
}

func TestSizeOfTheWholeRepo(t *testing.T) {
	b := sandbox(t)
	lines := func(n int) string { return strings.Repeat("f()\n// why\n\n", n) }
	b.write("a.ts", lines(600))
	b.write("b.ts", lines(450))
	b.commit("pnpm-lock.yaml", lines(900), "x")
	b.must("git", "add", "-A")
	b.must("git", "commit", "-qm", "x")
	b.remote()
	out := b.must("repokit", "size")
	b.says(out, "1 files with more than 500 lines of code; comments and blank lines are not counted", "  600  a.ts")
	b.silent(out, "b.ts", "pnpm-lock")
	b.says(b.must("repokit", "size", "400"), "2 files", "  450  b.ts")
	b.fails([]string{"not a number of lines"}, "repokit", "size", "many")

	b.must("git", "switch", "-qc", "work")
	b.commit("b.ts", lines(501), "x")
	b.says(b.must("repokit", "gate"), "note file-size", "b.ts  501 lines of code")
	b.commit(".repokit.yml", "limits: {enforce: true}\n", "x")
	b.fails([]string{"BLOCKED file-size", "b.ts  501 lines of code", "FAIL\n"}, "repokit", "gate")
	b.says(b.must("repokit", "status"), "limit    500 lines of code per file, comments and blank lines not counted")
}

func TestACheckWithoutItsTool(t *testing.T) {
	b := sandbox(t)
	b.write(".repokit.yml", "checks:\n  lint: no-such-tool-here .\n  test: \"false\"\n")
	out := b.fails([]string{"lint stopped at a command that is not here (exit 127)"}, "repokit", "run")
	b.silent(out, "test stopped")
	b.write("package.json", "{}\n")
	out = b.fails([]string{"Dependencies are not installed here"}, "repokit", "run")
	b.silent(out, "stopped at a command")
}

func TestGateNamesNewIgnoredSecrets(t *testing.T) {
	b := sandbox(t)
	b.commit(".gitleaksignore", "old.ts:generic-api-key:1\n", "x")
	b.remote()
	b.must("git", "switch", "-qc", "work")
	b.commit("a.ts", "f()\n", "x")
	b.silent(b.must("repokit", "gate"), "gitleaksignore")
	b.commit(".gitleaksignore", "old.ts:generic-api-key:1\n\n# a fixture\nnew.ts:generic-api-key:7\n", "x")
	out := b.must("repokit", "gate")
	b.says(out, "note secrets", "check that none is a real secret", "new.ts:generic-api-key:7")
	b.silent(out, "old.ts")
}

func TestGateNotesScriptsThatStopByName(t *testing.T) {
	b := sandbox(t)
	b.commit("scripts/old.sh", "pkill -f old\n", "x")
	b.remote()
	b.must("git", "switch", "-qc", "work")
	b.write("package.json", `{"scripts": {"stop": "pkill -f next", "free": "lsof -ti:3000 | xargs kill -9", "port": "npx kill-port 3000"}}`+"\n")
	b.write("Makefile", "stop:\n\t@kill $$(lsof -ti tcp:8080)\nown:\n\t@kill $$(cat server.pid)\n")
	b.write("scripts/dev.sh", "# never pkill here\nnode a.js &\nPID=$!\nkill \"$PID\"\npkill -P $$\necho 'to stop it: sudo pkill -f a'\nif x; then killall node; fi\nps aux | grep node | awk '{print $2}' | xargs kill\nps -p \"$PID\"\n")
	b.write("docs/a.md", "pkill -f next\n")
	b.write("src/a.ts", "run('pkill -f next')\n")
	b.must("git", "add", "-A")
	b.must("git", "commit", "-m", "x")
	out := b.must("repokit", "gate")
	b.says(out, "note stop-by-name", "package.json:1", "Makefile:2", "scripts/dev.sh:7", "scripts/dev.sh:8", "save the PID")
	b.silent(out, "Makefile:4", "dev.sh:1", "dev.sh:4", "dev.sh:5", "dev.sh:6", "dev.sh:9", "a.md:1", "a.ts:1", "old.sh")
}

func TestGateNotesJobsWithoutALimit(t *testing.T) {
	b := sandbox(t)
	const old = "on: push\njobs:\n  old:\n    runs-on: ubuntu-latest\n    steps: [{run: a}]\n"
	b.commit(".github/workflows/ci.yml", old, "x")
	b.remote()
	b.must("git", "switch", "-qc", "work")
	b.commit(".github/workflows/ci.yml", old+"  new:\n    runs-on: ubuntu-latest\n    steps: [{run: b, timeout-minutes: 3}]\n"+
		"  fine:\n    runs-on: ubuntu-latest\n    timeout-minutes: 10\n    steps: [{run: c}]\n  shared:\n    uses: ./.github/workflows/x.yml\n", "x")
	out := b.must("repokit", "gate")
	b.says(out, "note ci-timeout", ".github/workflows/ci.yml  new", "6 hours")
	b.silent(out, "ci.yml  old", "ci.yml  fine", "ci.yml  shared")
	b.must("git", "mv", ".github/workflows/ci.yml", ".github/workflows/test.yml")
	b.must("git", "commit", "-qm", "x")
	out = b.must("repokit", "gate")
	b.says(out, ".github/workflows/test.yml  new")
	b.silent(out, "test.yml  old")
	b.commit(".repokit.yml", "off: [ci-timeout, stop-by-name]\n", "x")
	b.silent(b.must("repokit", "gate"), "ci-timeout", "stop-by-name")
}
