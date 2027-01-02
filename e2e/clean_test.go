package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const lockedRoot = `# Workspace container: the root is an index, not a project.
#
# Deliberate index maintenance: WORKSPACE_INDEX=1 git commit -m "..."
#
# A job here is versioned with the workspace, travels on clone, and
# ` + "`flowkit hooks --verify`" + ` can prove it runs.

output:
  - summary
  - failure

pre-commit:
  parallel: false
  jobs:
    - name: lock-root
      run: |
        if [ "$WORKSPACE_INDEX" = "1" ]; then

          # allowed
          exit 0
        fi
        exit 1
    # what the root may have
    - name: allowed-paths
      run: python3 scripts/check-allowed.py   # reads the list

# Central flowkit hooks (secret scan, .env files). Tracked here
# because lefthook does not merge a remote of lefthook-local.yml.
remotes:
  - git_url: https://github.com/dPeluChe/skills
    ref: hooks-v0.4.0
    configs:
      - hooks/lefthook-base.yml

# our own, on push
pre-push:
  jobs:
    - run: "true"
`

func TestCleanAWorkspaceRootWithJobsOfItsOwn(t *testing.T) {
	b := sandbox(t)
	b.write("lefthook.yml", lockedRoot)
	b.write(".workspace-allowed", "README.md\nlefthook.yml\n.gitignore\nscripts/\n")
	b.write(".gitignore", "# an index\n*\n\n!.gitignore\n!README.md\n")
	b.write("scripts/check-allowed.py", "open('.workspace-allowed')\n")
	b.write("scripts/wire.sh", "grep dPeluChe/skills lefthook.yml && flowkit hooks --verify\n")
	b.write("Makefile", "hooks:\n\tlefthook install\n")
	b.write("CLAUDE.md", "Use `flowkit gate`.\n\n## preship config\n\n```yaml\nlint: make check\n```\n")
	b.must("git", "add", "-f", ".")
	b.commit("README.md", "x\n", "x")

	out := b.must("repokit", "clean", "--apply")
	b.says(out, "these run flowkit: scripts/wire.sh (flowkit hooks)", "change them in the same PR", "these docs still name a flowkit command: CLAUDE.md (flowkit gate)",
		"these name lefthook, and its config changes here: Makefile.", "`*` also ignores .repokit.yml", "keep one. These still read the old one: scripts/check-allowed.py", "the preship config in CLAUDE.md still has commands")
	b.says(b.read(".repokit.yml"), "lint: make check\n", "push: [lint]", "- scripts/\n")
	if got, want := b.read(".gitignore"), "# an index\n*\n!.repokit.yml\n\n!.gitignore\n!README.md\n"; got != want {
		t.Errorf(".gitignore:\n%s", got)
	}
	b.says(b.read(".workspace-allowed"), "scripts/\n.repokit.yml\n")
	want := `output:
  - summary
  - failure

pre-commit:
  parallel: false
  jobs:
    # what the root may have
    - name: allowed-paths
      run: python3 scripts/check-allowed.py   # reads the list

# our own, on push
pre-push:
  jobs:
    - run: "true"
`
	if got := b.read("lefthook.yml"); got != want {
		t.Errorf("lefthook.yml:\n%s", got)
	}
	b.says(b.must("git", "status", "--porcelain"), "?? .repokit.yml")
	out = b.fails([]string{"FAIL lint"}, "repokit", "gate") // there is no `make check` here
	b.silent(out, "BLOCKED")
}

// A list on one line cannot lose a line: the file is written again.
func TestCleanEditsAListOnOneLine(t *testing.T) {
	b := sandbox(t)
	b.commit("lefthook.yml", "extends: [hooks/lefthook-base.yml, mine.yml]\n\npre-commit: {commands: {a: {run: a}}}\n", "x")
	b.says(b.must("repokit", "clean", "--apply"), "the whole file is written again, without its blank lines")
	got := b.read("lefthook.yml")
	b.says(got, "mine.yml", "run: a")
	b.silent(got, "lefthook-base")
}

func TestCleanDropsTheListThatNobodyReads(t *testing.T) {
	b := sandbox(t)
	b.commit("lefthook.yml", "pre-commit:\n  jobs:\n    - name: lock-root\n      run: grep x .workspace-allowed\n", "x")
	b.commit(".workspace-allowed", "docs/\nREADME.md\n.repokit.yml\n", "x")
	b.says(b.must("repokit", "clean", "--apply"), "remove .workspace-allowed  now `only`", "remove lefthook.yml")
	if b.has(".workspace-allowed") {
		t.Error("the list is still there")
	}
}

func TestInitSaysThatGitIgnoresTheConfig(t *testing.T) {
	b := sandbox(t)
	b.write("go.mod", "module x\n")
	b.write(".gitignore", "*\n!go.mod\n")
	b.says(b.must("repokit", "init"), "note  git ignores .repokit.yml (.gitignore:1:*)")
}

func TestLefthooksAdviceIsNotFollowed(t *testing.T) {
	b := sandbox(t)
	b.commit("lefthook.yml", wired, "x")
	b.silent(b.must("repokit", "clean"), "core.hooksPath")
	hooks := filepath.Join(b.home, "globalhooks")
	if err := os.MkdirAll(hooks, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hooks, "pre-commit"), []byte("#!/bin/sh\n# Chain wrapper (flowkit): x\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	b.must("git", "config", "--global", "core.hooksPath", hooks)
	b.says(b.must("repokit", "clean"), "Do not: it turns off the hooks of every repo that is still on flowkit")
}

// The list that counts is the one at the end: an earlier commit could still touch what it had then.
func TestOnlyLooksAtHowTheBranchEnds(t *testing.T) {
	b := sandbox(t)
	b.remote()
	b.commit("wire.sh", "one\n", "x")
	b.commit(".repokit.yml", "only: [README.md, .repokit.yml, wire.sh]\n", "x")
	b.must("git", "push")
	b.must("git", "switch", "-qc", "feat")
	b.commit("wire.sh", "two\n", "x")
	b.must("git", "rm", "-q", "wire.sh")
	b.commit(".repokit.yml", "only: [README.md, .repokit.yml]\n", "x")
	b.must("repokit", "gate")
	b.must("git", "push", "-u", "origin", "feat")

	b.write("app.ts", "x\n")
	b.must("git", "add", ".")
	b.must("git", "commit", "--no-verify", "-m", "x")
	b.fails([]string{"BLOCKED only", "app.ts"}, "repokit", "gate")
	if out := b.fails([]string{"BLOCKED only", "app.ts"}, "git", "push"); strings.Contains(out, "wire.sh") {
		t.Error(out)
	}
}

// Each of these was lost or changed by an earlier version of clean.
func TestCleanKeepsWhatIsNotFlowkit(t *testing.T) {
	const remote = "remotes:\n  - git_url: https://github.com/dPeluChe/skills\n    configs: [hooks/lefthook-base.yml]\n"
	const lock = "    - name: lock-root\n      run: exit 1\n"
	for name, c := range map[string]struct{ in, want, says string }{
		"a folded script with deeper lines": {
			in:   remote + "\npre-push:\n  jobs:\n    - name: image\n      run: >\n        docker build \\\n          --tag app .\n",
			want: "\npre-push:\n  jobs:\n    - name: image\n      run: >\n        docker build \\\n          --tag app .\n",
		},
		"a hook with a merge": {
			in:   "common: &common\n  commands:\n    lint: {run: lint}\n\npre-commit:\n  <<: *common\n  jobs:\n" + lock,
			want: "common: &common\n  commands:\n    lint: {run: lint}\n\npre-commit:\n  <<: *common\n",
		},
		"a comment about it, deeper": {
			in:   "pre-commit:\n  # lock-root comes from dPeluChe/skills\n  # lint stays first: QA agreed\n  jobs:\n" + lock + "    - name: lint\n      run: |\n        # flowkit is a word here\n        lint\n",
			want: "pre-commit:\n  jobs:\n    - name: lint\n      run: |\n        # flowkit is a word here\n        lint\n",
			says: "These comments go too:\n        # lock-root comes from dPeluChe/skills\n        # lint stays first: QA agreed",
		},
		"a comment inside what goes": {
			in:   "pre-commit:\n  # QA agreed: lint runs in CI\n  jobs:\n" + lock + "        # no word about it\n\npre-push:\n  jobs:\n    - run: test\n",
			want: "pre-push:\n  jobs:\n    - run: test\n",
			says: "# QA agreed: lint runs in CI",
		},
	} {
		t.Run(name, func(t *testing.T) {
			b := sandbox(t)
			b.commit("lefthook.yml", c.in, "x")
			b.says(b.must("repokit", "clean"), c.says)
			b.must("repokit", "clean", "--apply")
			if got := b.read("lefthook.yml"); strings.TrimSpace(got) != strings.TrimSpace(c.want) {
				t.Errorf("got:\n%s", got)
			}
			b.silent(b.must("repokit", "status"), "flowkit still here")
		})
	}
}

func TestCleanFindsWhoReadsTheList(t *testing.T) {
	for reader, loose := range map[string]bool{"lefthook-jobs.yml": false, "scripts/not-added.sh": true, ".claude/hooks/check.sh": true, ".git/hooks/pre-commit": true} {
		t.Run(reader, func(t *testing.T) {
			b := sandbox(t)
			b.commit("lefthook.yml", "extends: [lefthook-jobs.yml]\n\npre-commit:\n  jobs:\n    - name: lock-root\n      run: exit 1\n", "x")
			b.commit(".gitignore", ".claude/\n", "x")
			b.commit(".workspace-allowed", "docs/\nREADME.md\n", "x")
			b.write(reader, "grep -q x .workspace-allowed\n")
			if !loose {
				b.must("git", "add", ".")
			}
			b.says(b.must("repokit", "clean", "--apply"), "keep one. These still read the old one: "+reader)
			if !b.has(".workspace-allowed") {
				t.Error("the list is gone")
			}
		})
	}
}

func TestOnlyAndTheIndex(t *testing.T) {
	b := sandbox(t)
	b.remote()
	b.commit(".repokit.yml", "only: [README.md, .repokit.yml, .gitignore, tools/run.sh]\n", "x")
	b.must("git", "push")
	b.must("git", "switch", "-qc", "feat")
	b.write("tools", "x\n") // a file, and later a folder with one that is allowed
	b.must("git", "add", ".")
	b.must("git", "commit", "--no-verify", "-m", "x")
	b.must("git", "rm", "-q", "tools")
	b.commit("tools/run.sh", "x\n", "x")
	b.must("repokit", "gate")
	b.must("git", "push", "-u", "origin", "feat")

	b.write("app.ts", "x\n")
	b.must("git", "add", ".")
	b.must("git", "commit", "--no-verify", "-m", "x")
	b.must("git", "update-index", "--skip-worktree", "app.ts") // as in a sparse checkout
	b.must("rm", "app.ts")
	b.fails([]string{"BLOCKED only", "app.ts"}, "repokit", "gate")

	b.must("git", "update-index", "--no-skip-worktree", "app.ts")
	b.write("app.ts", "x\n")
	b.must("git", "rm", "-q", "--cached", "app.ts")
	b.write(".gitignore", "app.ts\n")
	b.must("repokit", "gate") // the next commit takes it out
}

// Skills are often out of git, so only the main clone has them.
func TestCleanInAWorktree(t *testing.T) {
	b := sandbox(t)
	b.commit(".gitignore", ".claude/\n", "x")
	b.commit("lefthook.yml", wired, "x")
	b.write(".claude/skills/ship/SKILL.md", "Run `flowkit gate` first\n")
	b.says(b.must("repokit", "clean"), "these docs still name a flowkit command: .claude/skills/ship/SKILL.md (flowkit gate)")
	b.silent(b.must("repokit", "clean"), "only in the main clone")
	main := b.dir
	b.dir = filepath.Join(b.home, "wt")
	b.must("git", "-C", main, "worktree", "add", "-q", b.dir)
	b.says(b.must("repokit", "clean"), "only in the main clone", filepath.Join(main, ".claude/skills/ship/SKILL.md")+" (flowkit gate)", "Change `flowkit gate` first")
}

func TestInitDoesNotWriteThroughALink(t *testing.T) {
	b := sandbox(t)
	b.commit("go.mod", "module x\n\ngo 1.22\n", "x")
	out := filepath.Join(b.home, "out.yml")
	if err := os.Symlink(out, filepath.Join(b.dir, ".repokit.yml")); err != nil {
		t.Fatal(err)
	}
	b.fails([]string{".repokit.yml is a link"}, "repokit", "init")
	if _, err := os.Stat(out); err == nil {
		t.Error("it wrote out of the repo")
	}
}

func TestAHookThatNamesTheWrapperStays(t *testing.T) {
	b := sandbox(t)
	hooks := filepath.Join(b.home, "hooks")
	b.must("git", "config", "--global", "core.hooksPath", hooks)
	b.write("../hooks/pre-commit", "#!/bin/sh\n# Chain wrapper (flowkit): x\n")
	b.write("../hooks/pre-push", "#!/bin/sh\n# mine, in place of the\n# Chain wrapper (flowkit)\n")
	out := b.must("repokit", "clean", "--machine")
	b.says(out, "remove "+filepath.Join(hooks, "pre-commit"), "core.hooksPath stays", "pre-push")
	b.silent(out, "remove "+filepath.Join(hooks, "pre-push"))
}
