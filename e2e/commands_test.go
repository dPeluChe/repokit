package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestInitRunStatus(t *testing.T) {
	b := sandbox(t)
	b.fails([]string{"no known project"}, "repokit", "init")
	b.fails([]string{"repokit prompt"}, "repokit", "run")
	b.write("package.json", `{"scripts":{"lint":"true","test":"true","build":"true"},"devDependencies":{}}`)
	b.write("tsconfig.json", "{}")
	b.write("pnpm-lock.yaml", "")
	b.says(b.must("repokit", "init"), "from node", "lint: pnpm run lint", "typecheck: pnpm exec tsc --noEmit", "push: [lint, typecheck]")
	b.fails([]string{"already exists"}, "repokit", "init")
	b.write(".repokit.yml", "checks: {lint: 'true', test: 'exit 3'}\n")
	b.says(b.must("repokit", "run", "lint"), "repokit ok: lint in")
	b.fails([]string{"FAIL test"}, "repokit", "run")
	b.write(".repokit.yml", "checks: {lint: 'true', test: 'true'}\n")
	b.says(b.must("repokit", "run"), "repokit ok: lint 0s, test 0s (0s in total)")
	b.fails([]string{`"nope" is not in`}, "repokit", "run", "nope")
	b.says(b.must("repokit", "status"), "1.0.0", "registered", "push     lint")
	b.fails([]string{"unknown command"}, "repokit", "instal")
	b.fails([]string{"unexpected"}, "repokit", "install", "--agent")
}

func TestHelpOfOneCommand(t *testing.T) {
	b := sandbox(t)
	for _, args := range [][]string{{"clean", "--help"}, {"help", "clean"}, {"clean", "-h", "--apply"}} {
		out := b.must("repokit", args...)
		b.says(out, "clean [--apply]", "clean --machine", "`repokit help`")
		b.silent(out, "feedback", "janitor")
	}
	b.says(b.must("repokit", "feedback", "--help"), "feedback \"text\"", "done <number>")
	b.says(b.must("repokit", "--help"), "clean [--apply]", "janitor")
	b.fails([]string{"unknown command"}, "repokit", "nope", "--help")
}

func TestGate(t *testing.T) {
	b := sandbox(t)
	b.remote()
	b.commit(".repokit.yml", "checks: {lint: 'true', test: 'true', api: {run: 'false', when: api/}}\n", "config")
	b.must("repokit", "trust")
	b.commit("src/a.ts", "let a = 1\n", "x")
	b.must("git", "push")
	b.must("git", "switch", "-c", "feat")
	b.commit("src/a.ts", "let a = 2\n", "x")
	b.says(b.must("repokit", "gate"), "origin/main..HEAD", "ok   secrets, env-files", "ok   lowered-bar", "ok   file-size", "ok   lint", "ok   test", "skip api", "PASS")

	b.write("src/b.ts", "try { pay() } catch {}\n")
	b.commit("src/a.test.ts", "", "x")
	b.says(b.must("repokit", "gate"), "note swallowed-errors", "src/b.ts:1  catch {}", "PASS")
	b.must("rm", "src/b.ts")

	// a file git does not have yet counts too, and the index is left as it was
	b.write("src/new file.ts", "let a: any\n")
	b.fails([]string{"BLOCKED lowered-bar", "src/new file.ts:1  any", "FAIL"}, "repokit", "gate")
	b.says(b.must("git", "status", "--porcelain"), "?? ")

	b.write(".repokit.yml", "checks: {lint: 'true'}\nallow: [{rule: any, files: src/, until: 2999-01-01, why: port}]\n")
	b.fails([]string{"check test removed", "check api removed", "1 covered by `allow`", "src/new file.ts:1  any"}, "repokit", "gate")
	b.must("git", "restore", ".repokit.yml")
	b.must("rm", "src/new file.ts")

	b.write("k.txt", token)
	b.must("git", "add", ".")
	b.must("git", "commit", "--no-verify", "-m", "x")
	b.fails([]string{"BLOCKED secrets", "ok   lint", "FAIL"}, "repokit", "gate", "main")
	b.fails([]string{"fetch-depth"}, "repokit", "gate", "nope")
}

const wired = "# Managed by flowkit\nremotes:\n  - git_url: https://github.com/dPeluChe/skills\n    ref: hooks-v0.4.6\n    configs:\n      - hooks/lefthook-base.yml\n"

func TestCleanRepo(t *testing.T) {
	b := sandbox(t)
	b.says(b.must("repokit", "clean"), "nothing from flowkit")
	b.commit("lefthook.yml", wired, "x")
	b.commit("CLAUDE.md", "# x\n\n## preship config\n\n```yaml\nlint: npm run lint   # all\ntypecheck:\ntest: npm test\nloc_limit: 700\nhooks_skip: pre-push: \"not yaml\"\n```\n", "x")
	b.commit(".floor-guard-allow", "# c\nsrc/** * 2027-01-01 a port in progress\n", "x")
	stub, err := os.ReadFile("testdata/lefthook-stub.sh")
	if err != nil {
		t.Fatal(err)
	}
	b.write(".git/hooks/pre-commit", string(stub))
	b.write(".git/hooks/post-checkout", "#!/bin/sh\nexec lefthook run post-checkout \"$@\"\n")
	b.write(".git/hooks/pre-push", string(stub)+"./scripts/mine.sh\n")
	b.write(".git/hooks/post-merge", "#!/bin/sh\necho mine\n")
	b.write(".git/info/lefthook-remotes/skills/x", "")
	b.must("git", "config", "core.hooksPath", filepath.Join(b.dir, ".git/hooks"))

	b.says(b.must("repokit", "clean"), "would write .repokit.yml  from the preship config in CLAUDE.md", "would remove lefthook.yml", "Nothing changed")
	if !b.has("lefthook.yml") || b.has(".repokit.yml") {
		t.Fatal("the dry run changed something")
	}
	b.says(b.must("repokit", "clean", "--apply"), ".git/hooks/pre-push also runs commands of its own", "the preship config in CLAUDE.md still has commands")
	b.says(b.read(".repokit.yml"), "lint: npm run lint\n", "test: npm test\n", "push: [lint]", "file_lines: 700", "rule: lowered-bar", "why: a port in progress")
	for _, f := range []string{"lefthook.yml", ".floor-guard-allow", ".git/hooks/pre-commit", ".git/hooks/post-checkout", ".git/info/lefthook-remotes"} {
		if b.has(f) {
			t.Errorf("%s is still there", f)
		}
	}
	if !b.has(".git/hooks/post-merge") || !b.has(".git/hooks/pre-push") || !b.has(".git/repokit/flowkit/pre-commit") {
		t.Error("the user's hook or the backup is missing")
	}
	if out, _ := b.run("git", "config", "--local", "core.hooksPath"); out != "" {
		t.Errorf("hooksPath: %s", out)
	}
	b.says(b.must("repokit", "clean"), "nothing from flowkit")
}

func TestCleanNamesWhoStillCallsFlowkit(t *testing.T) {
	b := sandbox(t)
	b.commit("lefthook.yml", wired, "x")
	b.commit("CLAUDE.md", "## preship config\n\n```yaml\nlint: 'true'\nchecks: [flowkit changelog --branch]\nloc_limit: 500\n```\n", "x")
	b.commit("scripts/clean.sh", "command -v flowkit && flowkit janitor\n", "x")
	b.commit("docs/JOURNAL/a.md", "flowkit gate\n", "x")
	b.commit(".gitignore", ".claude/\n", "x")
	b.write(".claude/skills/ship/SKILL.md", "Run `flowkit gate`.\n")
	b.write(".claude/worktrees/w/x.sh", "flowkit gate\n")
	out := b.must("repokit", "clean")
	b.says(out, "file_lines: 500", "check flowkit-changelog-branch still calls flowkit\n", "FROM_FLOWKIT.md",
		"these run flowkit: scripts/clean.sh (flowkit janitor)", "these docs still name a flowkit command: .claude/skills/ship/SKILL.md (flowkit gate), CLAUDE.md (flowkit changelog)", "Change `flowkit gate` first")
	b.silent(out, "JOURNAL", "worktrees")
	b.must("repokit", "clean", "--apply")
	b.must("git", "add", ".repokit.yml")
	b.says(b.must("repokit", "clean"), "flowkit's hooks are not in this repo", "these run flowkit: .repokit.yml (flowkit changelog)", "a flowkit command: .claude/skills/ship/SKILL.md (flowkit gate), CLAUDE.md")
}

func TestCleanKeepsTheProjectsJobs(t *testing.T) {
	b := sandbox(t)
	b.commit("lefthook.yml", wired+"# ours\npre-commit:\n  commands:\n    fmt:\n      glob: \"*.swift\"\n      run: swift-format {staged_files}\n", "x")
	b.write(".git/hooks/pre-commit", "#!/bin/sh\necho lefthook\n")
	b.says(b.must("repokit", "clean", "--apply"), "edit lefthook.yml", "lefthook stays")
	got := b.read("lefthook.yml")
	b.says(got, "swift-format {staged_files}", "# ours")
	b.silent(got, "dPeluChe/skills", "remotes")
	if !b.has(".git/hooks/pre-commit") {
		t.Error("the stub the project's jobs need is gone")
	}
}

func TestCleanLosesNothing(t *testing.T) {
	stub, err := os.ReadFile("testdata/lefthook-stub.sh")
	if err != nil {
		t.Fatal(err)
	}
	b := sandbox(t)
	b.commit(".lefthook.yml", "pre-commit:\n  commands:\n    fmt: {run: fmt}\n", "x")
	b.write(".git/hooks/pre-commit", string(stub))
	b.says(b.must("repokit", "clean", "--apply"), "nothing from flowkit") // lefthook alone is not flowkit

	b.commit("lefthook.yml", "# about this file\n"+strings.TrimPrefix(wired, "# Managed by flowkit\n")+"pre-commit:\n  parallel: true\n  jobs:\n    - name: lock-root\n      run: exit 1\n  commands:\n    mylint: {run: mylint}\n", "x")
	b.commit(".workspace-allowed", "docs\nREADME.md # the index\n", "x")
	b.commit("docs/a.md", "x\n", "x")
	b.must("repokit", "clean", "--apply")
	b.says(b.read("lefthook.yml"), "mylint", "# about this file")
	b.silent(b.read("lefthook.yml"), "lock-root", "dPeluChe")
	b.says(b.read(".repokit.yml"), "- docs/\n", "- README.md\n")
	b.commit("docs/b.md", "x\n", "a file in an allowed folder")

	c := sandbox2(b, "edited")
	c.commit("lefthook.yml", wired, "x")
	c.write("lefthook.yml", wired+"# my edit\n")
	c.must("repokit", "clean", "--apply")
	if c.has("lefthook.yml") {
		t.Fatal("still there")
	}
	c.says(c.read(".git/repokit/flowkit/lefthook.yml"), "# my edit")
	c.write("lefthook.yml", wired+"# another edit\n") // somebody ran flowkit again
	c.must("repokit", "clean", "--apply")
	c.says(c.read(".git/repokit/flowkit/lefthook.yml"), "# my edit")
	c.says(c.read(".git/repokit/flowkit/lefthook.yml.1"), "# another edit")
}

func TestCleanBaseline(t *testing.T) {
	const file = ".gitleaks-baseline.json"
	for name, c := range map[string]struct {
		text, workflow, says string
		stays                bool
	}{
		"empty":    {"[]\n", "", "remove " + file, false},
		"reviewed": {`[{"RuleID":"x"}]`, "", "stays: it is not an empty list", true},
		"in use":   {"[]\n", "run: gitleaks git --baseline-path " + file + "\n", ".github/workflows/ci.yml names it", true},
	} {
		t.Run(name, func(t *testing.T) {
			b := sandbox(t)
			b.commit("lefthook.yml", wired, "x")
			b.write(".github/workflows/ci.yml", c.workflow)
			b.write("docs/NOTES.md", "flowkit wrote "+file+"\n")
			b.commit(file, c.text, "x")
			b.must("git", "add", ".")
			b.must("rm", ".github/workflows/ci.yml") // as in a sparse checkout: tracked, not on disk
			b.says(b.must("repokit", "clean", "--apply"), c.says)
			if b.has(file) != c.stays {
				t.Errorf("stays: %v, want %v", b.has(file), c.stays)
			}
		})
	}
}

func TestCleanWorkspaceRoot(t *testing.T) {
	b := sandbox(t)
	b.commit("lefthook.yml", "output: [summary]\npre-commit:\n  parallel: false\n  jobs:\n    - name: lock-root\n      run: exit 1\n", "x")
	b.commit("docs/a/b.md", "x\n", "x")
	b.commit("repos.txt", "x\n", "x")
	b.must("repokit", "clean", "--apply")
	b.says(b.read(".repokit.yml"), "- docs/\n", "- repos.txt\n")
	b.must("git", "add", "-A")
	b.must("git", "commit", "-m", "x")
	b.write("app.ts", "x")
	b.must("git", "add", "-A")
	b.fails([]string{"BLOCKED only"}, "git", "commit", "-m", "x")
}

func TestCleanMachine(t *testing.T) {
	b := sandbox(t)
	hooks := filepath.Join(b.home, "globalhooks")
	b.must("git", "config", "--global", "core.hooksPath", "~/globalhooks")
	if err := os.MkdirAll(hooks, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"pre-commit": "#!/bin/sh\n# Chain wrapper (flowkit): x\n", "pre-commit.old": "mine"} {
		if err := os.WriteFile(filepath.Join(hooks, name), []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	b.says(b.must("repokit", "clean", "--machine"), "would remove", "would unset core.hooksPath")
	b.must("repokit", "clean", "--machine", "--apply")
	if out, _ := b.run("git", "config", "--global", "core.hooksPath"); out != "" {
		t.Errorf("hooksPath: %s", out)
	}
	if _, err := os.Stat(filepath.Join(hooks, "pre-commit.old")); err != nil {
		t.Error("the user's old hook is gone")
	}
	if _, err := os.Stat(filepath.Join(b.home, ".config/repokit/flowkit/pre-commit")); err != nil {
		t.Error("no backup")
	}
	b.write("k.txt", token)
	b.must("git", "add", ".")
	b.fails([]string{"BLOCKED secrets"}, "git", "commit", "-m", "x")
}

func TestRepos(t *testing.T) {
	b := sandbox(t)
	b.must("git", "init", "-q", filepath.Join(b.dir, "sub"))
	b.write("sub/.repokit.yml", "")
	b.write("lefthook.yml", wired)
	b.says(b.must("repokit", "repos", "."), "flowkit  .\n", "repokit  sub\n", "1 repokit, 1 flowkit, 0 with both, 0 with neither")
}

func TestAgentGuard(t *testing.T) {
	b := sandbox(t)
	if err := os.MkdirAll(filepath.Join(b.home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	b.says(b.must("repokit", "install", "--agents"), "agent guard in "+b.home+"/.claude/settings.json", "skipped")
	ask := func(json string) (string, int) {
		cmd := exec.Command(filepath.Join(binDir, "repokit"), "agent")
		cmd.Env, cmd.Stdin = b.env, strings.NewReader(json)
		out, _ := cmd.CombinedOutput()
		return string(out), cmd.ProcessState.ExitCode()
	}
	for json, want := range map[string]int{
		`{"tool_name":"Bash","tool_input":{"command":"git push -f"}}`:                                         2,
		`{"tool_name":"Bash","tool_input":{"command":"git push"}}`:                                            0,
		`{"tool_name":"Write","tool_input":{"file_path":"/x/a.ts","content":"k = '` + token + `'"}}`:          2,
		`{"tool_name":"Write","tool_input":{"file_path":"/x/a.ts","content":"k = process.env.K"}}`:            0,
		`{"tool_name":"Write","tool_input":{"file_path":"/x/.env.production","content":"A=1"}}`:               2,
		`{"tool_name":"apply_patch","tool_input":{"command":"*** Add File: a.ts\n+k = \"` + token + `\"\n"}}`: 2,
		`{"tool_name":"mcp__x__y","tool_input":{"command":["a"],"edits":"b","content":{"deep":1}}}`:           0,
		`{"tool_name":"Write","tool_input":{"file_path":"/x/.env.example","content":"A=your-token-here"}}`:    0,
	} {
		if out, code := ask(json); code != want || strings.Contains(out, token) {
			t.Errorf("%s: exit %d\n%s", json, code, out)
		}
	}
	b.write(".repokit.yml", "off: [env-files]\n")
	if out, code := ask(`{"tool_name":"Write","tool_input":{"file_path":"` + b.dir + `/new/dir/.env.development","content":"A=1"}}`); code != 0 {
		t.Errorf("the repo has env-files off: %s", out)
	}
}

// A person decides what may be right: Claude Code can put the question to them, Codex cannot.
func TestAgentGuardAsks(t *testing.T) {
	b := sandbox(t)
	call := func(command, more string, env ...string) (string, int) {
		cmd := exec.Command(filepath.Join(binDir, "repokit"), "agent")
		cmd.Env = append(slices.Clone(b.env), env...)
		cmd.Stdin = strings.NewReader(`{"hook_event_name":"PreToolUse","session_id":"s","cwd":"` + b.dir + `","tool_name":"Bash","tool_input":{"command":"` + command + `"}` + more + `}`)
		out, _ := cmd.CombinedOutput()
		return string(out), cmd.ProcessState.ExitCode()
	}
	claude := "CLAUDE_PROJECT_DIR=" + b.dir
	for _, c := range []struct {
		command, more string
		env           []string
		code          int
		says          string
	}{
		{"rm -rf ~", "", []string{claude}, 0, `"permissionDecision":"ask"`},
		{"REPOKIT_GUARD=off git push -f", "", []string{claude}, 0, `"permissionDecision":"ask"`},
		{"git push -f", "", []string{claude}, 2, "BLOCKED"},
		{"rm -rf dist", "", []string{claude}, 0, ""},
		{"REPOKIT_GUARD=off git push", "", []string{claude}, 0, ""},
		{"rm -rf ~", `,"permission_mode":"bypassPermissions"`, []string{claude}, 2, "BLOCKED"},
		{"rm -rf ~", `,"turn_id":"t"`, []string{claude}, 2, "Nobody can approve it in this session"},
		{"git push -f", `,"permission_mode":"auto"`, []string{claude}, 2, "Only if the person"},
		{"REPOKIT_GUARD=off git push -f", `,"permission_mode":"auto"`, []string{claude}, 0, `"permissionDecision":"ask"`},
		// where nobody sees a question, the agent does not approve itself
		{"REPOKIT_GUARD=off rm -rf ~", `,"turn_id":"t"`, nil, 2, "Nobody can approve it in this session"},
		{"REPOKIT_GUARD=off git push -f", `,"turn_id":"t"`, []string{claude}, 2, "Nobody can approve it in this session"},
		{"REPOKIT_GUARD=off git push -f", `,"permission_mode":"bypassPermissions"`, []string{claude}, 2, "Nobody can approve it in this session"},
		{"REPOKIT_GUARD=off git push -f", `,"permission_mode":"dontAsk"`, []string{claude}, 2, "Nobody can approve it in this session"},
		{"REPOKIT_GUARD=off git push", `,"permission_mode":"dontAsk"`, []string{claude}, 0, ""},
		{"git push -f", `,"turn_id":"t"`, []string{"REPOKIT_GUARD=off"}, 0, ""},
		{"rm -rf ~", "", []string{claude, "REPOKIT_GUARD=off"}, 0, ""},
	} {
		out, code := call(c.command, c.more, c.env...)
		if code != c.code || !strings.Contains(out, c.says) || c.says == "" && strings.Contains(out, "ermission") {
			t.Errorf("%s %s: exit %d\n%s", c.command, c.more, code, out)
		}
	}
}

func TestHelpSaysHowItEnds(t *testing.T) {
	b := sandbox(t)
	b.says(b.must("repokit", "gate", "--help"), "--require-checks", "NOTHING REVIEWED", "exits with 1")
	b.says(b.must("repokit", "help"), "Exit codes: 0")
	b.fails([]string{`unknown command "bogus"`}, "repokit", "help", "bogus")
	b.says(b.must("repokit", "version", "--help"), "Exit codes: 0")
	b.says(b.must("repokit", "help", "setup"), "Exit codes: 0")
	b.says(b.must("repokit", "feedback", "-h"), "write down what repokit got wrong")
	b.silent(b.fails(nil, "repokit", "feedback", "what does", "-h", "do"), "write down what repokit got wrong")
}

// Nobody marks a build as heavy by hand, and a push that builds the whole app is one that people go around.
func TestInitMarksWhatCompiles(t *testing.T) {
	b := sandbox(t)
	b.write("Makefile", "build:\n\txcodebuild build\ntest:\n\tcd Packages/Core && swift test\nlint:\n\ttrue\n")
	b.commit("Packages/Core/Package.swift", "", "x")
	b.write("CLAUDE.md", "## ship config\n\n```yaml\nlint: make lint\ntypecheck: make build\nbuild: make build\ntest: make test\n```\n")
	b.silent(b.must("repokit", "prompt"), "No linter found", "Other projects in folders")
	out := b.must("repokit", "init")
	b.says(out, "min_version: 0.2.6", "typecheck:\n    run: make build\n    heavy: true\n  test:\n    run: make test\n    heavy: true\npush: [lint]")
	if strings.Count(out, "run: make build") != 1 {
		t.Errorf("the same command twice:\n%s", out)
	}
	b.silent(b.must("repokit", "status"), "heavy")
	b.says(b.must("repokit", "status", "--json"), `"heavy": true`)
	b.silent(out, "a push runs no check")
	swift := sandbox2(b, "swift")
	swift.commit("Package.swift", "", "x")
	swift.says(swift.must("repokit", "init"), "push: []", "note  a push runs no check")
	b.write(".repokit.yml", "checks: {lint: make lint, build: make build, test: make test}\n")
	b.says(b.must("repokit", "status"), "heavy    build, test: it compiles and does not wait for its turn")
}
