package e2e

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

func TestGateWithNothingToReview(t *testing.T) {
	b := sandbox(t)
	b.write(".github/workflows/ci.yml", "on: push\njobs:\n  a:\n    runs-on: x\n    steps:\n      - uses: them/act@v1\n")
	b.write("a.ts", "try { send() } catch {}\n")
	b.commit(".repokit.yml", "checks:\n  lint: \"true\"\nlimits: {file_lines: 1}\npush: []\n", "x")
	b.write("old.ts", "a()\nb()\n")
	b.must("git", "add", "-A")
	b.must("git", "commit", "-m", "y")
	b.remote()
	out := b.must("repokit", "gate")
	b.says(out, "skip every rule  nothing differs from origin/main", "ok   lint", "PASS  the checks only")
	b.silent(out, "ok   swallowed-errors", "ok   lowered-bar")
	b.says(b.must("repokit", "gate", "--rules"), "NOTHING REVIEWED")

	out = b.must("repokit", "gate", "--all")
	b.says(out, "nothing here blocks", "    2  old.ts", "a.ts:1  catch {}", "note ci-timeout", "ci.yml:6  them/act@v1", "ok   data-files", "Not looked at here")
	b.fails([]string{"takes no base"}, "repokit", "gate", "--all", "origin/main")
}

func TestGateAsData(t *testing.T) {
	b := sandbox(t)
	b.remote()
	b.must("git", "switch", "-qc", "work")
	b.write(".repokit.yml", "checks:\n  good: \"true\"\n  bad: echo no && false\n  web: {run: \"true\", when: \"web/**\"}\npush: []\n")
	b.commit("a.ts", "try { send() } catch {}\n", "x")
	read := func(args ...string) (r struct {
		Version, Base, Result string
		Rules                 []struct {
			Rule, Status string
			Lines        []string
		}
		Checks []struct{ Name, Status, Log string }
	}) {
		out, err := b.run("repokit", args...)
		if wrong := json.Unmarshal([]byte(out), &r); wrong != nil || (err != nil) != (r.Result == "fail") {
			t.Fatalf("%v, %v: %s", wrong, err, out)
		}
		return r
	}
	r := read("gate", "--json")
	if r.Version != "1.0.0" || r.Base != "origin/main" || r.Result != "fail" || len(r.Checks) != 3 {
		t.Fatalf("%+v", r)
	}
	status := map[string]string{}
	for _, c := range r.Checks {
		status[c.Name] = c.Status
	}
	for _, f := range r.Rules {
		status[f.Rule] = f.Status
	}
	for name, want := range map[string]string{"good": "pass", "bad": "fail", "web": "skipped", "swallowed-errors": "note", "file-size": "ok"} {
		if status[name] != want {
			t.Errorf("%s: %q, want %q", name, status[name], want)
		}
	}
	if r := read("gate", "--json", "--rules"); r.Result != "rules-only" || len(r.Checks) != 0 {
		t.Errorf("%+v", r)
	}
	if r := read("gate", "--json", "--all"); r.Result != "audit" {
		t.Errorf("%+v", r)
	}
	b.says(b.must("repokit", "status", "--json"), `"config": true`, `"trusted": true`, `"name": "web"`, `"when": "web/**"`)
}

func TestRunNamesWhatPassed(t *testing.T) {
	b := sandbox(t)
	b.write(".repokit.yml", "checks:\n  build: \"true\"\n  lint: \"false\"\npush: []\n")
	b.silent(b.fails([]string{"FAIL lint", "1 failed, 1 passed: build 0s"}, "repokit", "run"), "repokit ok")
	b.silent(b.must("repokit", "run", "build"), "passed:")
}

// npx is a fake one: it says what it was told and never uses the network.
func TestNoPackageFromTheNetwork(t *testing.T) {
	b := sandbox(t)
	b.write("../fake/npx", "#!/bin/sh\n[ \"$npm_config_yes\" = false ] && { echo 'npm error npx canceled due to missing packages and no YES option: [\"tsc@2.0.4\"]'; exit 1; }\necho downloaded\n")
	b.must("chmod", "+x", filepath.Join(b.home, "fake", "npx"))
	b.write(".repokit.yml", "checks:\n  typecheck: PATH=\""+filepath.Join(b.home, "fake")+":$PATH\" npx tsc --noEmit\n")
	b.write("package.json", `{"devDependencies": {"typescript": "^5"}}`)
	b.says(b.fails([]string{"FAIL typecheck", "Dependencies are not installed here: run `npm install` first"}, "repokit", "run"))
	b.write("package.json", `{"workspaces": ["apps/*"]}`)
	b.says(b.fails([]string{"FAIL typecheck", "run `npm install` first"}, "repokit", "run"))
	b.write("package.json", `{}`) // a tool that no install brings
	b.must("repokit", "run")
	b.write("package.json", `{"devDependencies": {"typescript": "^5"}}`)
	b.write("node_modules/x/a", "x")
	b.must("repokit", "run")
	b.must("rm", "-r", "node_modules", "package.json")
	b.write(".repokit.yml", "checks:\n  typecheck: cd apps/web && PATH=\""+filepath.Join(b.home, "fake")+":$PATH\" npx tsc --noEmit\n")
	b.write("apps/web/package.json", `{"devDependencies": {"typescript": "^5"}}`)
	b.says(b.fails([]string{"FAIL typecheck", "run `cd apps/web && npm install` first"}, "repokit", "run"))
	b.write("package.json", `{"workspaces": ["apps/*"]}`) // installed from the root
	b.write("node_modules/x/a", "x")
	b.must("repokit", "run")
	// the package that is not TypeScript, already in the cache of npx: it runs, and the reason is the same
	b.must("rm", "-r", "node_modules")
	b.write("../fake/npx", "#!/bin/sh\necho 'This is not the tsc command you are looking for'\necho 'To get access to the TypeScript compiler, tsc, from the command line'\nexit 1\n")
	b.says(b.fails([]string{"FAIL typecheck", "Dependencies are not installed here"}, "repokit", "run"))
}

func TestGateNamesAnAllowThatCoversNothing(t *testing.T) {
	b := sandbox(t)
	b.remote()
	b.must("git", "switch", "-qc", "work")
	entry := func(rule, files string) string {
		return "  - {rule: " + rule + ", files: \"" + files + "\", until: " + time.Now().AddDate(0, 2, 0).Format(time.DateOnly) + ", why: x}\n"
	}
	b.commit(".repokit.yml", "allow:\n"+entry("supression", "a/**")+entry("any", "a/[")+entry("any", "b/"), "x")
	out := b.must("repokit", "gate")
	b.says(out, "note lowered-bar  these `allow` entries cover nothing", "rule: supression", "files: a/[")
	b.silent(out, "files: b/")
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
	b.write(".gitattributes", "b.ts linguist-generated\n")
	b.silent(b.must("repokit", "size", "400"), "b.ts")
	b.write("LICENSE", strings.Repeat("words\n", 600))
	b.silent(b.must("repokit", "size", "400"), "LICENSE")
	b.says(b.must("repokit", "gate"), "note file-size") // no PR shows a file that is only here
	b.must("git", "add", ".gitattributes")
	b.must("git", "commit", "-qm", "x")
	b.silent(b.must("repokit", "gate"), "note file-size")
	b.must("git", "reset", "-q", "--hard", "HEAD~1")
	// of this machine and not of the repo: no PR shows it
	b.write(".git/info/attributes", "b.ts linguist-generated\n")
	b.says(b.must("repokit", "size", "400"), "b.ts")
	b.write(".git/info/attributes", "")
	b.write("../attributes", "b.ts linguist-generated\n")
	b.must("git", "config", "--global", "core.attributesFile", filepath.Join(b.home, "attributes"))
	b.says(b.must("repokit", "gate"), "note file-size")
	b.commit(".repokit.yml", "limits: {enforce: true}\n", "x")
	b.fails([]string{"BLOCKED file-size", "b.ts  501 lines of code", "FAIL\n"}, "repokit", "gate")
	b.says(b.must("repokit", "status"), "limit    500 lines of code per file, comments and blank lines not counted")
}

func TestACheckWithoutItsTool(t *testing.T) {
	b := sandbox(t)
	b.write(".repokit.yml", "checks:\n  lint: no-such-tool-here .\n  test: \"false\"\n")
	out := b.fails([]string{"lint stopped at a command that is not here (no-such-tool-here)"}, "repokit", "run")
	b.silent(out, "test stopped")
	// make ends with 2, with or without a shell in between
	b.write("Makefile", "alone:\n\tno-such-tool-here .\nshell:\n\tcd . && no-such-tool-here .\nreal:\n\tcat no-such-file\n")
	b.write(".repokit.yml", "checks:\n  alone: make alone\n  shell: make shell\n  real: make real\n")
	out = b.fails([]string{"alone stopped at a command that is not here (no-such-tool-here)", "shell stopped at a command that is not here (no-such-tool-here)"}, "repokit", "run")
	b.silent(out, "real stopped")
	b.commit("a.ts", "f()\n", "x")
	b.fails([]string{`"missing": "no-such-tool-here"`}, "repokit", "gate", "--json")
	b.must("git", "rm", "-q", "--cached", "a.ts")
	b.write(".repokit.yml", "checks:\n  lint: no-such-tool-here .\n")
	b.write("package.json", `{"devDependencies": {"eslint": "^9"}}`)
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

// A branch can bring an exception, which a person reads, but not one that covers all of it or never ends.
func TestANewAllowIsSaid(t *testing.T) {
	b := sandbox(t)
	rules := ".eslintrc.json"
	b.commit(rules, "{\"rules\": {\"no-unused-vars\": \"error\"}}\n", "x")
	allow := func(files, until string) {
		b.write(".repokit.yml", "checks: {lint: 'true'}\nallow: [{rule: lowered-bar, files: '"+files+"', until: "+until+", why: port}]\n")
	}
	b.must("git", "switch", "-qc", "feat")
	b.write(rules, "{\"rules\": {\"no-unused-vars\": \"off\"}}\n")
	b.fails([]string{"BLOCKED lowered-bar"}, "repokit", "gate")
	soon := time.Now().AddDate(0, 2, 0).Format(time.DateOnly)
	allow(rules, soon)
	b.says(b.must("repokit", "gate"), "this branch adds these `allow` entries", "lowered-bar in .eslintrc.json until "+soon+": port", "PASS")
	for _, all := range []string{"**", "**/*", "./"} {
		allow(all, soon)
		b.fails([]string{"BLOCKED lowered-bar  this branch adds an `allow` that covers too much", "every file"}, "repokit", "gate")
	}
	allow(rules, "2099-01-01")
	b.fails([]string{"covers too much", "more than a year"}, "repokit", "gate")
	b.must("git", "add", ".")
	b.must("git", "commit", "-m", "x")
	b.must("git", "switch", "-q", "main")
	b.must("git", "merge", "-q", "feat")
	b.must("git", "switch", "-qc", "next")
	b.commit("a.txt", "x", "x")
	b.silent(b.must("repokit", "gate"), "`allow`") // it was there before this branch
}

func TestTheGateAsksWhoSeesTheRepo(t *testing.T) {
	b := sandbox(t)
	b.commit("a.txt", "x", "x")
	b.remote()
	b.must("git", "switch", "-qc", "work")
	b.commit(".github/workflows/ci.yml", "on: pull_request\npermissions: {}\njobs:\n  a: {runs-on: self-hosted, timeout-minutes: 5}\n", "x")
	bin := filepath.Join(b.home, "bin")
	b.env = append(b.env, "PATH="+bin+string(os.PathListSeparator)+binDir+string(os.PathListSeparator)+os.Getenv("PATH"), "GITHUB_EVENT_PATH=")
	gh := func(script string) {
		if err := errors.Join(os.MkdirAll(bin, 0o755), os.WriteFile(filepath.Join(bin, "gh"), []byte("#!/bin/sh\n"+script+"\n"), 0o755)); err != nil {
			t.Fatal(err)
		}
	}
	gh("echo PRIVATE")
	b.says(b.must("repokit", "gate"), "ok   ci-hardening")
	gh("echo PUBLIC")
	b.says(b.must("repokit", "gate"), "this repo is public, so anybody's")
	gh("exit 1")
	b.says(b.must("repokit", "gate"), "which could not be checked")
	b.write("../event.json", `{"repository":{"private":true}}`)
	b.env = append(b.env, "GITHUB_EVENT_PATH="+filepath.Join(b.home, "event.json"))
	b.says(b.must("repokit", "gate"), "ok   ci-hardening")
}

func TestANoteThatTheRepoWantsToBlock(t *testing.T) {
	b := sandbox(t)
	b.commit(".repokit.yml", "off: [orphans]\n", "x")
	b.remote()
	b.must("git", "switch", "-qc", "work")
	b.commit("a.ts", "try { f() } catch {}\n", "x")
	job := "on: push\npermissions: {}\njobs:\n  a:\n    runs-on: ubuntu-latest\n    timeout-minutes: 5\n"
	b.commit(".github/workflows/ci.yml", job, "x")
	out := b.must("repokit", "gate")
	b.says(out, "note swallowed-errors", "a.ts:1")
	b.silent(out, "runs on", "BLOCKED")

	b.write(".repokit.yml", "off: [orphans]\nblock: [swallowed-errors]\nci: {runners: [team-small]}\n")
	b.fails([]string{"BLOCKED swallowed-errors", "a.ts:1", "note ci-hardening", "ci.yml:5  a  runs on ubuntu-latest", "FAIL\n"}, "repokit", "gate", "--rules")
	b.says(b.must("repokit", "gate", "--all"), "note swallowed-errors", "nothing here blocks")
	b.fails([]string{`"blocked"`, `"fail"`}, "repokit", "gate", "--json")
	b.commit("b.ts", "try { f() } catch {}\n", "x") // a commit still goes in
	b.write("many.ts", strings.Repeat("try { f() } catch {}\n", 12))
	b.says(b.must("repokit", "gate", "--all"), "more\n", "the same command with `--json` has all of them")
	b.says(b.must("repokit", "gate", "--all", "--json"), "many.ts:12")
	b.write("many.ts", "")

	b.write("a.ts", "f()\n")
	b.write("b.ts", "f()\n")
	b.says(b.must("repokit", "gate"), "ok   swallowed-errors")
	b.must("git", "add", "-A")
	b.must("git", "commit", "-qm", "x")
	b.must("git", "push", "-q", "origin", "HEAD:main")
	b.must("git", "fetch", "-q")
	b.write(".repokit.yml", "off: [orphans]\nci: {runners: [team-small]}\n")
	b.fails([]string{"swallowed-errors no longer fails the gate"}, "repokit", "gate")
	b.write(".repokit.yml", "off: [orphans]\nblock: [swallowed-errors]\nci: {runners: [team-small, ubuntu-latest]}\n")
	b.fails([]string{"now lets a job run on ubuntu-latest"}, "repokit", "gate", "--rules")
}
