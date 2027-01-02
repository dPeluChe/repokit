package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCommitRules(t *testing.T) {
	b := sandbox(t)
	b.commit("a.txt", "hello\n", "first") // a repo with no commits yet

	b.write("conf.ts", "const k = \""+token+"\"\n")
	b.must("git", "add", ".")
	out := b.fails([]string{"BLOCKED secrets", "conf.ts:1", "github-pat", ".gitleaksignore: conf.ts:"}, "git", "commit", "-m", "x")
	b.silent(out, token, "\x1b[")
	b.must("git", "rm", "-q", "-f", "--cached", "conf.ts")

	b.write("app/.env.local", "A=1\n")
	b.must("git", "add", "-f", "app/.env.local")
	b.fails([]string{"BLOCKED env-files", "app/.env.local"}, "git", "commit", "-m", "x")
	b.must("git", "rm", "-q", "-f", "--cached", "app/.env.local")

	if out := b.commit(".env.example", "A=\n", "template\n\nCo-Authored-By: Claude <noreply@anthropic.com>"); !strings.Contains(out, "removed the agent signature") {
		t.Errorf("signature: %s", out)
	}
	if msg := b.must("git", "log", "-1", "--format=%B"); strings.Contains(msg, "Claude") {
		t.Errorf("kept: %s", msg)
	}
	b.write("only-unstaged.txt", token)
	b.commit("b.txt", "fine\n", "the working tree is not the commit")
}

func TestFalsePositiveHasAWayOut(t *testing.T) {
	b := sandbox(t)
	b.write("conf.ts", "const k = \""+token+"\"\n")
	b.must("git", "add", ".")
	out := b.fails(nil, "git", "commit", "-m", "x")
	_, line, _ := strings.Cut(out, ".gitleaksignore: ")
	line, _, _ = strings.Cut(line, "\n")
	b.commit(".gitleaksignore", line+"\n", "listed")
}

func TestRepoAndMachineSecretRules(t *testing.T) {
	b := sandbox(t)
	rule := func(id, re string) string {
		return "[extend]\nuseDefault = true\n[[rules]]\nid = \"" + id + "\"\nregex = '''" + re + "'''\n"
	}
	b.commit(".gitleaks.toml", rule("ours", "zz_[0-9]{6}"), "rules")
	if err := os.MkdirAll(filepath.Join(b.home, ".config/repokit"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(b.home, ".config/repokit/gitleaks.toml"), []byte(rule("mine", "yy_[0-9]{6}")), 0o600); err != nil {
		t.Fatal(err)
	}
	b.write("a.txt", "zz_123456\n")
	b.write("b.txt", "yy_123456\n")
	b.write("c.txt", token+"\n")
	mcp := "dp" + "at_" + strings.Repeat("0a1b2c3d", 8)
	b.write("d.txt", mcp+"\n")
	b.must("git", "add", ".")
	b.fails([]string{"ours", "mine", "github-pat", "dpat"}, "git", "commit", "-m", "x")

	// the same rules when an agent writes the file
	for text, rule := range map[string]string{"zz_123456": "(ours)", "yy_123456": "(mine)", mcp: "(dpat)"} {
		stopped, out := b.writes("sub/new.txt", text)
		if b.says(out, "a possible secret "+rule); !stopped {
			t.Errorf("%s went in", rule)
		}
	}
	if stopped, out := b.writes("new.txt", "zz_12 dpat_<your-token>"); stopped {
		t.Errorf("stopped for nothing: %s", out)
	}
	// and the paths of the config mean the same: from the top of the repo, wherever the agent stands
	b.write("base.toml", rule("base", "xx_[0-9]{6}"))
	b.write(".gitleaks.toml", "[extend]\npath = \"base.toml\"\n[[rules]]\nid = \"ours\"\nregex = 'zz_[0-9]{6}'\npath = '^config/'\n[allowlist]\npaths = ['^fixtures/']\n")
	for file, want := range map[string]bool{"config/a": true, "new/config/a": false, "fixtures/a": false} {
		if stopped, out := b.writes(file, "zz_123456"); stopped != want {
			t.Errorf("zz in %s: stopped is %v\n%s", file, stopped, out)
		}
	}
	if stopped, _ := b.writes("a", "xx_123456"); !stopped {
		t.Error("the base config was not read")
	}
	if stopped, _ := b.writes("fixtures/a", "xx_123456"); stopped {
		t.Error("the commit takes this file")
	}
	b.write(".gitleaks.toml", rule("ours", "zz_[0-9]{6}"))
	b.write("sub/a", "")
	below := *b
	below.dir = filepath.Join(b.dir, "sub")
	if out, err := below.run("repokit", "feedback", "it said zz_123456"); err == nil {
		t.Errorf("feedback from a subfolder kept a secret: %s", out)
	}
	if err := os.Symlink(filepath.Join(b.dir, "sub"), filepath.Join(b.home, "back")); err != nil {
		t.Fatal(err)
	}
	if stopped, out := b.writes("../back/new", "zz_123456"); !stopped {
		t.Errorf("a link into the repo missed its rules: %s", out)
	}
	b.write(".gitleaks.toml", "[[rules")
	if stopped, out := b.writes(".gitleaks.toml", rule("ours", "zz_[0-9]{6}")); stopped {
		t.Errorf("nobody can repair the config: %s", out)
	}
}

// A workspace where several repos adopted it, each in a branch that is not checked out.
func TestTrustRepos(t *testing.T) {
	b := sandbox(t)
	one, two, all := sandbox2(b, "apps/one"), sandbox2(b, "apps/two"), sandbox2(b, "none")
	all.dir = filepath.Join(b.home, "apps")
	for _, r := range []*box{one, two} {
		r.commit("a.txt", "a\n", "x")
		r.must("git", "switch", "-q", "-c", "chore/repokit")
		r.commit(".repokit.yml", "checks:\n  lint: echo "+filepath.Base(r.dir)+"\n  test: |\n    echo first\n    echo second\n", "x")
		r.must("git", "branch", "copy")
	}
	one.must("git", "switch", "-q", "main")
	one.must("git", "switch", "-q", "-c", "odd")
	one.commit(".repokit.yml", "checks: {lint: \"echo ok \\e[8m; rm x\"}\n", "it hides a part")
	// with no hook: repokit does not let anybody commit this one
	one.must("sh", "-c", `blob=$(echo 'checks: [' | git hash-object -w --stdin)
tree=$(printf "100644 blob $blob\t.repokit.yml\n" | git mktree)
git branch broken $(git commit-tree -p main -m x $tree)`)
	one.must("git", "switch", "-q", "main")

	out := all.must("repokit", "trust", "--repos")
	all.says(out, one.dir+"\n", "chore/repokit", "copy", "    lint: echo one\n", "    test: echo first\n        echo second\n", "lint: \"echo ok \\x1b[8m; rm x\"",
		"does not load in: broken", two.dir+"\n  this folder, ", "lint: echo two", "Nothing is approved yet")
	all.silent(out, "\x1b")
	if n := strings.Count(out, "echo one"); n != 1 {
		t.Errorf("the same commands %d times:\n%s", n, out)
	}
	_, code, _ := strings.Cut(out, "--approve ")
	code, _, _ = strings.Cut(code, "\n")
	link := filepath.Join(b.home, "link")
	if err := os.Symlink(all.dir, link); err != nil {
		t.Fatal(err)
	}
	all.file("gone/.git", "gitdir: /nowhere\n")
	all.says(all.must("repokit", "trust", "--repos", link), "Nothing is approved yet", "note  git cannot read "+filepath.Join(all.dir, "gone"), "--approve "+code)
	all.fails([]string{"needs the code"}, "repokit", "trust", "--repos", "--approve")

	two.commit(".repokit.yml", "checks: {lint: echo changed}\n", "a pull in between")
	all.fails([]string{"nothing was approved", "their code is"}, "repokit", "trust", "--repos", "--approve", code)
	two.says(two.must("repokit", "status"), "nobody approved")
	two.must("git", "reset", "-q", "--hard", "HEAD~1")
	all.says(all.must("repokit", "trust", "--repos", ".", "--approve", code), "Approved", "3 sets")
	two.silent(two.must("repokit", "status"), "nobody approved")
	one.must("git", "switch", "-q", "chore/repokit")
	one.silent(one.must("repokit", "status"), "nobody approved")
	all.says(all.must("repokit", "trust", "--repos"), "no command waits for an approval in the 2 repos", "does not load in: broken")
	all.fails([]string{"nothing waits"}, "repokit", "trust", "--repos", "--approve", code)
}

// A hook in a worktree reads the file that is there, whatever its branch says.
func TestTrustReposReadsWorktrees(t *testing.T) {
	b := sandbox(t)
	ws := *b
	ws.dir = filepath.Join(b.home, "ws")
	one := sandbox2(b, "ws/dist") // a repo with the name of a build folder
	config := func(says string) string { return "checks: {lint: echo " + says + "}\n" }
	one.commit(".repokit.yml", config("merged-before"), "x")
	tree := func(name string, args ...string) *box {
		c := *b
		c.dir = filepath.Join(b.home, "trees", name)
		one.must("git", append([]string{"worktree", "add", "-q", c.dir}, args...)...)
		return &c
	}
	tree("merged", "-b", "merged")
	tree("merged-2", "-b", "merged-2")
	loose := tree("detached", "--detach")
	loose.commit(".repokit.yml", config("in-no-branch"), "x")
	dirty := tree("dirty", "-b", "dirty")
	dirty.write(".repokit.yml", config("not-committed"))
	gone := tree("gone", "-b", "gone")
	if err := os.RemoveAll(gone.dir); err != nil {
		t.Fatal(err)
	}
	one.commit(".repokit.yml", config("main-now"), "x")

	out := ws.must("repokit", "trust", "--repos")
	ws.says(out, "  this folder, main\n    lint: echo main-now", "worktree "+loose.dir+"\n    lint: echo in-no-branch", "worktree "+dirty.dir+"\n    lint: echo not-committed",
		"trees/merged, worktree ", "trees/merged-2\n    lint: echo merged-before")
	_, code, _ := strings.Cut(out, "--approve ")
	code, _, _ = strings.Cut(code, "\n")
	ws.says(ws.must("repokit", "trust", "--repos", "--approve", code), "4 sets")
	for _, r := range []*box{one, loose, dirty} {
		r.silent(r.must("repokit", "status"), "nobody approved")
	}
	ws.says(ws.must("repokit", "trust", "--repos"), "in the 1 repos of "+ws.dir+", 3 folders down, links not followed")

	// only worktrees here: their clone is somewhere else, or is bare
	trees := *b
	trees.dir = filepath.Join(b.home, "trees")
	dirty.write(".repokit.yml", config("only-here"))
	for _, from := range []*box{&trees, dirty} {
		out = from.must("repokit", "trust", "--repos")
		from.says(out, "lint: echo only-here")
		if n := strings.Count(out, "echo only-here"); n != 1 {
			t.Errorf("%d times:\n%s", n, out)
		}
	}
	b.gh()
	trees.says(trees.must("repokit", "janitor", "--repos"), "1 repos in ")
	bare := filepath.Join(b.home, "bare.git")
	b.must("git", "clone", "-q", "--bare", one.dir, bare)
	for _, name := range []string{"x", "y"} {
		b.must("git", "-C", bare, "worktree", "add", "-q", "-b", name, filepath.Join(b.home, "of-bare", name))
	}
	b.file("../of-bare/y/.repokit.yml", config("in-y"))
	out = b.must("repokit", "trust", "--repos", filepath.Join(b.home, "of-bare"))
	b.says(out, "lint: echo main-now", "lint: echo in-y")
	b.says(b.must("repokit", "janitor", "--repos", filepath.Join(b.home, "of-bare")), "1 repos in ")
	ws.must("mkdir", "-p", filepath.Join(b.home, "far/a/b/c"))
	ws.must("git", "init", "-q", filepath.Join(b.home, "far/a/b/c/repo"))
	ws.fails([]string{"no git repo in " + filepath.Join(b.home, "far") + ", 3 folders down"}, "repokit", "trust", "--repos", filepath.Join(b.home, "far"))
}

func TestChecksOnCommitAndPush(t *testing.T) {
	b := sandbox(t)
	b.remote()
	b.must("git", "switch", "-c", "feat")
	b.commit(".repokit.yml", "checks:\n  quick: test ! -f bad\n  lint: \"test ! -f lint-bad || { echo 'src/a.ts:4:2: error: no'; exit 1; }\"\n  proof: {run: echo proof-ran && false, when: \"api/**\"}\ncommit: [quick]\npush: [lint, proof]\n", "config")

	out := b.commit("a.ts", "let a = 1\n", "not trusted")
	b.says(out, "quick did NOT run", "repokit trust")
	b.says(b.must("repokit", "run", "quick"), "note trust", "a push that needs them stops")
	b.says(b.must("repokit", "gate", "--rules"), "note trust", "PASS")
	b.fails([]string{"BLOCKED trust  lint did NOT run", "reads " + b.dir + "/.repokit.yml and runs:", "cd '" + b.dir + "' && repokit trust"}, "git", "push", "-u", "origin", "feat")
	b.must("git", "switch", "-q", "-c", "unneeded", "main")
	b.commit(".repokit.yml", "checks: {api: {run: 'false', when: 'api/**'}}\npush: [api]\n", "no check applies")
	b.must("git", "push", "-u", "origin", "unneeded")
	b.must("git", "switch", "-q", "feat")
	b.must("repokit", "trust")
	b.silent(b.must("repokit", "run", "quick"), "trust")
	b.silent(b.must("repokit", "status"), "trust")
	b.must("git", "switch", "-c", "changed")
	b.write(".repokit.yml", "checks: {quick: echo other-command}\ncommit: [quick]\n")
	b.must("git", "add", ".repokit.yml")
	b.says(b.must("git", "commit", "-m", "a pull can change the commands"), "quick did NOT run", "or they changed")
	b.must("git", "switch", "feat")
	b.write("bad", "")
	b.write("a.ts", "let a = 2\n")
	b.must("git", "add", "a.ts")
	b.fails([]string{"FAIL quick", "Run again: repokit run quick"}, "git", "commit", "-m", "x")
	b.must("rm", "bad")
	b.must("git", "commit", "-m", "fine")

	b.write("lint-bad", "")
	b.write("TODO.md", "")
	b.fails([]string{"not in this push, but the checks read it too", ": lint-bad\n", "FAIL lint  1 error", "  src/a.ts:4:2  error: no", "Full output: "}, "git", "push", "-u", "origin", "feat")
	b.must("rm", "lint-bad")
	out = b.must("git", "push", "-u", "origin", "feat")
	b.says(out, "repokit ok: lint in ", "note docs")
	b.silent(out, "proof-ran", "not in this push")

	b.commit("api/x.ts", "let b = 1\n", "api")
	b.fails([]string{"FAIL proof", "proof-ran"}, "git", "push")
	b.must("git", "reset", "-q", "--soft", "HEAD~1")
	b.must("git", "rm", "-q", "-f", "--cached", "api/x.ts")

	b.commit("NOTES.md", "x\n", "docs")
	b.write("lint-bad", "")
	b.says(b.must("git", "push"), "only .md files")
}

// A check that starts a server in the background and ends well holds nobody.
func TestACheckLeavesSomethingRunning(t *testing.T) {
	b := sandbox(t)
	b.commit(".repokit.yml", "checks:\n  test: sleep 20 & echo started\n  lint: sleep 20 & false\n", "x")
	b.must("repokit", "trust")
	start := time.Now()
	b.says(b.must("repokit", "run", "test"), "test")
	b.fails([]string{"FAIL lint"}, "repokit", "run", "lint")
	if took := time.Since(start); took > 12*time.Second {
		t.Errorf("took %s", took)
	}
}

func TestPushFindsASecretCommittedWithoutHooks(t *testing.T) {
	b := sandbox(t)
	b.remote()
	b.must("git", "switch", "-c", "feat")
	b.write("k.txt", token+"\n")
	b.must("git", "add", ".")
	b.must("git", "commit", "--no-verify", "-m", "sneaky")
	b.must("git", "rm", "-q", "k.txt")
	b.must("git", "commit", "-m", "removed later")
	b.fails([]string{"BLOCKED secrets", "(commit ", "change the key"}, "git", "push", "-u", "origin", "feat")
	b.must("git", "switch", "-c", "other", "main")
	b.fails([]string{"BLOCKED secrets"}, "git", "push", "origin", "feat")
	b.must("git", "push", "-u", "origin", "other")
	b.must("git", "tag", "v1")
	b.must("git", "push", "origin", "v1")
	b.must("git", "push", "origin", "--delete", "other")
}

var longFile = strings.Repeat("let a = 1\n", 501)

func TestCommitNotes(t *testing.T) {
	b := sandbox(t)
	b.remote()
	long := longFile
	out := b.commit("src/big.ts", long, "x")
	b.says(out, "note default-branch", "note file-size", "src/big.ts  501 lines of code, limit 500 (+501 here)")
	b.must("git", "switch", "-c", "feat")
	out = b.commit("src/big.ts", strings.Replace(long, "1", "2", 1), "touched, not longer")
	b.silent(out, "note")
	out = b.commit("src/a.ts", "// @ts-ignore\nlet a = 1\n", "x")
	b.says(out, "note lowered-bar", "src/a.ts:1  suppression")
	b.silent(out, "default-branch")
	b.says(b.commit("package-lock.json", "{}", "x"), "note lockfile", "doctor --lint")

	b.commit(".repokit.yml", "off: [file-size, lowered-bar, lockfile]\n", "x")
	b.silent(b.commit("src/b.ts", "// @ts-ignore\n"+long, "x"), "note")
}

func TestFlowkitRepoIsQuiet(t *testing.T) {
	b := sandbox(t)
	b.remote()
	b.commit("lefthook.yml", "remotes:\n  - git_url: https://github.com/dPeluChe/skills\n", "x")
	b.silent(b.commit("a.ts", "// @ts-ignore\n", "x"), "note")
}

func TestDoneTasksOnceADay(t *testing.T) {
	b := sandbox(t)
	b.remote()
	b.must("git", "switch", "-c", "feat")
	b.commit("docs/TASK_TODO.md", "- [x] a\n- [ ] b\n", "x")
	b.says(b.must("git", "push", "-u", "origin", "feat"), "note done-tasks  1 finished")
	b.commit("docs/x.md", "x\n", "x")
	b.silent(b.must("git", "push"), "done-tasks")
}

func TestWorkspaceRoot(t *testing.T) {
	b := sandbox(t)
	b.commit(".repokit.yml", "only: [README.md, docs/]\n", "x")
	b.commit("docs/a.md", "x\n", "x")
	b.write("app/index.ts", "x\n")
	b.must("git", "add", ".")
	b.fails([]string{"BLOCKED only", "app/index.ts"}, "git", "commit", "-m", "x")
}

func TestOwnHooksAndWorktrees(t *testing.T) {
	b := sandbox(t)
	b.commit("a.txt", "x\n", "x")
	b.must("git", "config", "core.hooksPath", ".husky")
	b.write(".husky/pre-commit", "#!/bin/sh\necho own-hook\n")
	b.must("chmod", "+x", ".husky/pre-commit")
	b.says(b.commit("b.txt", "x\n", "x"), "own-hook")

	wt := *b
	wt.dir = filepath.Join(b.home, "wt")
	b.must("git", "worktree", "add", "-q", "-b", "wt", wt.dir)
	wt.write("k.txt", token)
	wt.must("git", "add", ".")
	wt.fails([]string{"BLOCKED secrets"}, "git", "commit", "-m", "x")
	sub := *b
	sub.dir = filepath.Join(b.dir, "deep")
	b.write("deep/k.txt", token)
	sub.must("git", "add", ".")
	sub.fails([]string{"BLOCKED secrets", "deep/k.txt"}, "git", "commit", "-m", "x")
}

func TestBrokenConfigStopsButStillGuards(t *testing.T) {
	b := sandbox(t)
	b.write(".repokit.yml", "chekcs: {}\n")
	b.write("k.txt", token)
	b.must("git", "add", ".")
	b.fails([]string{"BLOCKED secrets"}, "git", "commit", "-m", "x")
	b.must("git", "rm", "-q", "-f", "--cached", "k.txt")
	b.fails([]string{"chekcs"}, "git", "commit", "-m", "x")
	b.write(".repokit.yml", "min_version: 9.0.0\nfuture: 1\n")
	b.fails([]string{"needs repokit 9.0.0", "repokit update"}, "git", "commit", "-am", "x")
}

func TestMergeBringsOthersWorkQuietly(t *testing.T) {
	b := sandbox(t)
	b.remote()
	b.must("git", "switch", "-c", "feat")
	b.commit("b.ts", "let b = 1\n", "x")
	b.must("git", "switch", "main")
	b.commit("src/a.ts", "// @ts-ignore\n", "x")
	b.must("git", "switch", "feat")
	b.must("git", "merge", "--no-commit", "main")
	b.silent(b.must("git", "commit", "-m", "merge"), "note")
}

func TestPushOfOnlyDocs(t *testing.T) {
	b := sandbox(t)
	b.remote()
	b.commit(".repokit.yml", "checks:\n  lint: echo all >> .git/ran\n  words: {run: echo words >> .git/ran, when: '{src/**,docs/**}'}\n  web: {run: echo web >> .git/ran, when: 'web/**'}\npush: [lint, words, web]\n", "x")
	b.must("repokit", "trust")
	b.must("git", "push")
	b.must("rm", "-f", ".git/ran")
	b.commit("web/README.md", "x\n", "x")
	b.says(b.must("git", "push"), "only .md files in this push: checks skipped")
	b.commit("docs/a.md", "x\n", "x")
	b.says(b.must("git", "push"), "repokit ok: words")
	b.commit("src/a.ts", "x\n", "x")
	b.write("docs/b.md", "x\n")
	b.write("web/b.md", "x\n")
	b.silent(b.must("git", "push"), "web/b.md")
	b.commit("src/a.ts", "y\n", "x")
	b.says(b.must("git", "push"), "the checks read it too and can pass or fail because of it: docs/b.md")
	if got := b.read(".git/ran"); got != "words\nall\nwords\nall\nwords\n" {
		t.Errorf("ran %q", got)
	}
}

// To run the commands of a clone is to run the code of whoever wrote it.
func TestNothingRunsBeforeAPersonReadsIt(t *testing.T) {
	b := sandbox(t)
	b.asks = true
	b.env = append(b.env, "CI=")
	b.commit(".repokit.yml", "checks:\n  lint: touch ran; false\n  typecheck: touch ran\n  \"\\u202Etest\": touch ran\npush: [lint]\n", "x")
	b.must("git", "switch", "-qc", "feat")
	b.write("a.ts", "let a = 1\n")
	b.must("git", "add", ".")
	shown := []string{"BLOCKED trust  nobody approved the commands", "lint: touch ran; false"}
	b.says(b.fails(append(shown, "`repokit run --yes`", `"\u202etest": touch ran`), "repokit", "run"), "Nothing ran")
	b.silent(b.fails([]string{"typecheck: touch ran", "`repokit run typecheck --yes`"}, "repokit", "run", "typecheck"), "lint:")
	b.fails(append(shown, "ok   secrets", "FAIL", "`repokit gate --yes`"), "repokit", "gate")
	b.fails([]string{"`repokit gate main --yes`"}, "repokit", "gate", "main")
	b.must("git", "branch", "a;b", "main")
	b.fails([]string{"`repokit gate 'a;b' --yes`"}, "repokit", "gate", "a;b")
	b.fails([]string{`"trust"`, `"blocked"`}, "repokit", "gate", "--json")
	b.fails(append(shown, "`repokit doctor --lint --yes`"), "repokit", "doctor", "--lint")
	b.must("repokit", "gate", "--rules")
	if b.has("ran") {
		t.Error("a command ran")
	}
	b.must("repokit", "run", "typecheck", "--yes")
	if !b.has("ran") {
		t.Error("--yes did not run it")
	}
	b.fails(shown, "repokit", "run") // this time, not for good
	b.fails([]string{"Run again: repokit run lint --yes"}, "repokit", "run", "lint", "--yes")
	b.fails([]string{"`repokit doctor --strict --yes`"}, "repokit", "doctor", "--strict")
	b.env = append(b.env, "CI=false")
	b.fails(shown, "repokit", "run")
	b.env = append(b.env, "CI=true")
	b.must("repokit", "run", "typecheck")
	b.env = append(b.env, "CI=")
	b.must("repokit", "trust")
	b.must("repokit", "run", "typecheck")
	b.fails([]string{"FAIL lint"}, "repokit", "gate")
}

// The same commands in another clone run other files.
func TestAYesIsForOneClone(t *testing.T) {
	b := sandbox(t)
	b.asks = true
	b.env = append(b.env, "CI=")
	b.write(".repokit.yml", "checks:\n  lint: repokit run typecheck\n  typecheck: touch ran\n  far lint: cd other && repokit run typecheck\n  \"it's $(x)\": \"false\"\n")
	b.must("git", "init", "-q", "other")
	b.must("cp", ".repokit.yml", "other/.repokit.yml")
	b.fails([]string{"`repokit run 'far lint' 'it'\\''s $(x)' --yes`"}, "repokit", "run", "far lint", "it's $(x)")
	b.fails([]string{"Run again: repokit run 'it'\\''s $(x)' --yes"}, "repokit", "run", "it's $(x)", "--yes")
	b.fails([]string{"can run too"}, "repokit", "run", "lint")
	b.fails([]string{"BLOCKED trust"}, "repokit", "run", "far lint", "--yes")
	if b.has("other/ran") {
		t.Error("the yes went to another clone")
	}
	b.must("repokit", "run", "lint", "--yes")
	if !b.has("ran") {
		t.Error("a check could not call another one")
	}
	b.write("other/.repokit.yml", "checks:\n  typecheck: echo no; false\n")
	b.must("sh", "-c", "cd other && repokit trust")
	b.silent(b.fails([]string{"Run again: repokit run typecheck"}, "repokit", "run", "far lint", "--yes"), "typecheck --yes")
}
