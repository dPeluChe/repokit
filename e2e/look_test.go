package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrompt(t *testing.T) {
	b := sandbox(t)
	b.says(b.must("repokit", "prompt"), "blocks secrets", "No known project here", "keep:", "repokit run",
		"Goal: give this repo", "1. Write .repokit.yml", "Never go around it", "6. repokit janitor", "do not run --apply", "7. Commit", "Then tell the person")
	b.write("api/go.mod", "module x\n")
	b.write("web/package.json", `{"scripts":{"lint":"true"}}`)
	b.says(b.must("repokit", "prompt"), "Found here, from api (go), web (node)", "lint-web:", "run: cd web && npm run lint", "when: web/**")
	if b.has(".repokit.yml") {
		t.Error("prompt wrote a file")
	}
	b.says(b.must("repokit", "init"), "nobody ran them yet", "push: [lint-api, lint-web")
	b.says(b.must("repokit", "run", "lint-web"), "repokit ok")

	b.write("package.json", `{"scripts":{"lint":"true"}}`)
	b.write(".repokit.yml", "checks: {lint: 'true'}\n")
	b.says(b.must("repokit", "prompt"), "already has .repokit.yml: lint", "without a check: api", "Goal: check that", "1. Compare")

	b.commit("lefthook.yml", wired, "x")
	b.says(b.must("repokit", "setup"), "Goal: move this repo from flowkit", "1. Compare", "Then `repokit clean`")
	b.must("git", "rm", "-q", "--cached", "lefthook.yml")
	b.must("rm", ".repokit.yml")
	b.says(b.must("repokit", "prompt"), "Goal: move this repo from flowkit", "1. repokit clean ")
	outside := *b
	outside.dir = b.home
	outside.says(outside.must("repokit", "prompt", b.dir), "Repo: "+b.dir, "Goal: move this repo")
	outside.fails([]string{"not a git repo"}, "repokit", "prompt")

	c := sandbox2(b, "bare")
	c.write("lefthook.yml", wired)
	text := c.must("repokit", "prompt")
	c.says(text, "1. Write .repokit.yml by hand. Then `repokit clean`")
	_, example, _ := strings.Cut(text, "an error:\n")
	example, _, _ = strings.Cut(example, "Tests and builds")
	c.write(".repokit.yml", strings.ReplaceAll("\n"+example, "\n  ", "\n"))
	c.says(c.must("repokit", "status"), "commit   lint", "push     lint")

	d := sandbox2(b, "root")
	d.write("lefthook.yml", "pre-commit:\n  jobs:\n    - name: lock-root\n      run: exit 1\n")
	d.write(".workspace-allowed", "docs\n")
	d.says(d.must("repokit", "prompt"), "Goal: move this repo from flowkit", "- docs\n", "skip steps 2 and 3, and in step 6 run `repokit janitor --repos`", "1. repokit clean ")
	d.must("repokit", "clean", "--apply")
}

func TestPromptWithoutALinter(t *testing.T) {
	b := sandbox(t)
	b.commit("package.json", `{"scripts": {"dev": "vite", "build": "vite build", "preview": "vite preview"}}`, "x")
	b.says(b.must("repokit", "prompt"), "Found here, from node", "build: npm run build", "push: []", "No linter found")
	b.write("package.json", `{"scripts": {"lint": "eslint .", "build": "vite build"}}`)
	b.silent(b.must("repokit", "prompt"), "No linter found", "npm run build")
}

func TestPushSaysThereIsNoConfigOnceADay(t *testing.T) {
	b := sandbox(t)
	b.remote()
	b.commit("notes.md", "x\n", "x")
	b.silent(b.must("git", "push"), "repokit prompt")
	b.commit("a.ts", "let a = 1\n", "x")
	b.says(b.must("git", "push"), "note checks  no lint or test ran", "repokit prompt")
	b.commit("a.ts", "let a = 2\n", "x")
	b.silent(b.must("git", "push"), "repokit prompt")
}

func TestDocsForAgents(t *testing.T) {
	b := sandbox(t)
	b.write("AGENTS.md", "# x\n")
	out := b.must("repokit", "docs")
	b.says(out, "nothing was checked")
	b.silent(out, "repokit ok")
	b.write("src/a.ts", "a\n")
	b.write("AGENTS.md", "Read `src/b.ts`, `src/.../c.ts` and `src/a.ts`.\n")
	b.write("docs/GUIDE.md", "Read `src/d.ts`.\n")
	out = b.must("repokit", "docs")
	b.says(out, "note  1 paths or commands in the instructions for agents", "AGENTS.md:1  src/b.ts", "note  1 paths in the text", "docs/GUIDE.md:1  src/d.ts", "repokit ok")
	b.silent(out, "c.ts")
}

// The root of a workspace talks about the repos cloned in it, and they talk about the root.
func TestDocsInAWorkspace(t *testing.T) {
	b := sandbox(t)
	b.write(".gitignore", "api/\nweb/\n")
	b.write("Makefile", "up:\n\techo\n")
	b.write("docs/PLAN_A.md", "x\n")
	b.write("README.md", "`docs/GUIDES/DEV.md` and `make docker` of the api; `docs/GONE.md` `make nope`\n")
	b.commit("docs/ARCHITECTURE/CONTRACT.md", "x\n", "x")
	api, web := sandbox2(b, "repo/api"), sandbox2(b, "repo/web")
	api.write("Makefile", "docker:\n\techo\n")
	api.write("docs/GUIDES/DEV.md", "`docs/ARCHITECTURE/CONTRACT.md` `make up` in the workspace; `docs/LOST.md` `docs/ONLY_WEB.md` `make never`\n")
	web.write("docs/ONLY_WEB.md", "x\n")
	out := b.must("repokit", "docs")
	b.says(out, "docs/GONE.md", "make nope")
	b.silent(out, "DEV.md", "make docker")
	out = api.must("repokit", "docs")
	b.says(out, "docs/LOST.md", "docs/ONLY_WEB.md", "make never")
	b.silent(out, "CONTRACT.md", "make up")

	// the gate says what the branch broke, also when a clone here has a file with that name
	b.write("README.md", "`docs/PLAN_A.md` `make up` `make docker`\n")
	b.must("git", "add", ".")
	b.must("git", "commit", "-m", "x")
	b.must("git", "switch", "-qc", "feat")
	api.write("docs/PLAN_A.md", "x\n")
	b.must("git", "rm", "-q", "docs/PLAN_A.md")
	b.write("Makefile", "down:\n\techo\n")
	web.write("Makefile", "up:\n\techo\n")
	out = b.must("repokit", "gate", "main")
	b.says(out, "docs/PLAN_A.md", "make up")
	b.silent(out, "make docker")

	// a worktree in the repo is the same project: what its branch took out is out
	api.commit("docs/OLD.md", "x\n", "x")
	api.must("git", "worktree", "add", "-q", "-b", "w", ".claude/worktrees/w")
	w := *api
	w.dir = filepath.Join(api.dir, ".claude/worktrees/w")
	w.must("git", "rm", "-q", "docs/OLD.md")
	w.write("docs/B.md", "`docs/OLD.md` `docs/ARCHITECTURE/CONTRACT.md`\n")
	out = w.must("repokit", "docs")
	b.says(out, "docs/OLD.md")
	b.silent(out, "CONTRACT.md")

	// the folder of a clone with no files has the clones beside it, not in it
	b.must("git", "clone", "-q", "--bare", api.dir, "../apart/app.git")
	b.must("git", "-C", "../apart/app.git", "worktree", "add", "-q", "../w", "w")
	sandbox2(b, "apart/other").write("docs/OLD.md", "x\n")
	w.dir = filepath.Join(b.home, "apart/w")
	w.write("docs/B.md", "`docs/OLD.md`\n")
	w.must("git", "rm", "-q", "docs/OLD.md")
	b.says(w.must("repokit", "docs"), "docs/OLD.md")
}

// The same workspace, with its repos cloned beside the root and not inside.
func TestDocsNameReposBesideThisOne(t *testing.T) {
	b := sandbox(t)
	api := sandbox2(b, "api")
	api.write("docs/DEV.md", "x\n")
	b.write("../plain/README.md", "x\n")
	b.write("docs/MAP.md", "[a](../api/docs/DEV.md) [b](../api/docs/GONE.md) [c](../plain/README.md) [d](../repo/docs/MAP.md)\n")
	b.fails([]string{"FAIL docs  4 links", "../api/docs/DEV.md"}, "repokit", "docs") // nothing says that api is a repo of this one
	b.write(".gitignore", "/api/\n/repo/\n/plain/\n")
	out := b.fails([]string{"FAIL docs  3 links", "../api/docs/GONE.md", "../plain/README.md", "../repo/docs/MAP.md"}, "repokit", "docs")
	b.silent(out, "DEV.md")
	b.write(".gitignore", "")
	b.write("api/main.go", "package main\n") // now api is a folder of this repo
	b.fails([]string{"FAIL docs  4 links", "../api/docs/DEV.md"}, "repokit", "docs")
}

func TestDocsNameWhatIsElsewhere(t *testing.T) {
	b := sandbox(t)
	b.write("Makefile", "up:\n\techo\n")
	b.write("src/a.ts", "a\n")
	b.write("docs/robots.txt", "x\n")
	b.write("README.md", "[api](api/AGENTS.md) [lost](web/AGENTS.md) `src/made.ts` `make -C api go` `make check`\n")
	b.fails([]string{"FAIL docs  2 links"}, "repokit", "docs")
	b.write(".repokit.yml", "elsewhere: [api/, src/made.ts]\n")
	out := b.fails([]string{"FAIL docs  1 links", "web/AGENTS.md", "make check  no Makefile has that target"}, "repokit", "docs")
	b.silent(out, "api/AGENTS.md", "made.ts", "make -C")
	b.write(".repokit.yml", "elsewhere: [api/, src/made.ts, make check]\n")
	b.silent(b.fails([]string{"FAIL docs  1 links"}, "repokit", "docs"), "make check")
	b.silent(b.must("repokit", "orphans"), "robots.txt")
}

func TestDocsAndOrphans(t *testing.T) {
	b := sandbox(t)
	b.write("package.json", `{"main":"src/index.ts"}`)
	b.write("src/index.ts", "import './a'\n")
	b.write("src/a.ts", "export const a = 1\n")
	b.write("src/old.ts", "export const o = 1\n")
	b.write("README.md", "[guide](docs/GUIDE.md)\n")
	b.fails([]string{"FAIL docs", "README.md:1  docs/GUIDE.md  does not exist"}, "repokit", "docs")
	out := b.must("repokit", "orphans")
	b.says(out, "Nobody names them (1)", "src/old.ts  1 lines  not committed yet", "do not delete")
	b.silent(out, "src/a.ts", "Docs that")
	for _, n := range []string{"n1", "n2", "n3"} {
		b.write("docs/RESEARCH/"+n+".md", "x\n")
	}
	out = b.must("repokit", "orphans")
	b.says(out, "Nobody names them (1)", "Docs that no other doc links", "(3)", "  docs/RESEARCH/  3")
	b.silent(out, "n1.md")
	b.says(b.must("repokit", "orphans", "--all"), "  docs/RESEARCH/n1.md")
	b.write(".repokit.yml", "keep: [src/old.ts]\n")
	b.says(b.must("repokit", "orphans"), "docs/RESEARCH/  3", "somebody names every other file")
	b.write(".repokit.yml", "keep: [src/old.ts, docs/RESEARCH/]\n")
	b.write("docs/GUIDE.md", "`npm run nope`\n")
	b.write("package.json", `{"main":"src/index.ts","scripts":{"dev":"x"}}`)
	b.says(b.must("repokit", "orphans"), "somebody names every file")
	b.says(b.must("repokit", "docs"), "looked up 1 links, 0 paths and 1 commands of 5 docs", "note  1 commands", "docs/GUIDE.md:1  npm run nope", "repokit ok")
}

func TestGateSaysWhatTheBranchLeftBehind(t *testing.T) {
	b := sandbox(t)
	b.remote()
	b.write("package.json", `{"main":"src/index.ts","scripts":{"dev":"x"}}`)
	b.write("src/index.ts", "import './a'\n")
	b.write("src/a.ts", "export const a = 1\n")
	b.write("src/older.ts", "export const o = 1\n")
	b.write("docs/B.md", "x\n")
	b.write("docs/src/c.txt", "x\n")
	b.write("docs/E.md", "`src/c.txt`\n")
	b.commit("README.md", "[b](docs/B.md) [gone before](docs/C.md)\n`npm run dev` `npm run never`\n", "x")
	b.must("ln", "-s", "index.ts", "src/link.ts")
	b.must("git", "add", ".")
	b.must("git", "commit", "-m", "x")
	b.must("git", "push")
	b.must("git", "switch", "-c", "feat")
	b.write("package.json", `{"main":"src/index.ts","scripts":{"start":"x"}}`)
	b.write("src/index.ts", "export {}\n")
	b.must("git", "mv", "docs/B.md", "docs/D.md")
	b.must("rm", "src/link.ts", "docs/src/c.txt")
	b.write("src/link.ts", "export const l = 1\n")
	out := b.must("repokit", "gate")
	b.says(out, "note doc-links", "README.md:1  docs/B.md", "README.md:2  npm run dev", "docs/E.md:1  src/c.txt", "note orphans", "  src/a.ts", "  src/link.ts", "RULES ONLY")
	b.silent(out, "older", "docs/C.md", "npm run never")
	b.write(".repokit.yml", "off: [orphans, doc-links]\n")
	b.silent(b.must("repokit", "gate"), "note orphans", "note doc-links")
}

// A word that goes away with a comment says nothing about the file that has that name.
func TestGateDoesNotBlameTheBranchForOldOrphans(t *testing.T) {
	b := sandbox(t)
	b.remote()
	b.write("package.json", `{"main":"src/index.ts"}`)
	b.write("src/index.ts", "// logger is useful here\n")
	b.commit("src/logger.ts", "export const l = 1\n", "x")
	b.must("git", "add", ".")
	b.must("git", "commit", "-m", "x")
	b.must("git", "push")
	b.must("git", "switch", "-c", "feat")
	b.write("src/index.ts", "export {}\n")
	b.write("src/logger.ts", "export const l = 2\n")
	b.says(b.must("repokit", "gate"), "ok   orphans", "ok   doc-links")
}

func TestInitWithOddFolders(t *testing.T) {
	b := sandbox(t)
	b.remote()
	for _, dir := range []string{"a-b", "a/b", "app[1]", "we're here"} {
		b.write(dir+"/package.json", `{"scripts":{"lint":"false"}}`)
	}
	b.says(b.must("repokit", "init"), "lint-a-b:", "lint-a-b-2:", "app\\[1\\]/**")
	b.must("git", "add", ".")
	b.must("git", "commit", "-m", "x")
	b.fails([]string{"FAIL lint-app[1]", "FAIL lint-we're here"}, "git", "push")
}

func TestSkills(t *testing.T) {
	b := sandbox(t)
	b.says(b.must("repokit", "skills"), "No agent has skills")

	// the set of skills that the machine clones
	up := sandbox2(b, "upstream")
	up.commit("skills/one/SKILL.md", "---\nname: one\ndescription: does one thing\n---\n", "one")
	clone := filepath.Join(b.home, "clone")
	b.must("git", "clone", "-q", up.dir, clone)
	link := func(from, to string) {
		t.Helper()
		to = filepath.Join(b.home, to)
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(from, to); err != nil {
			t.Fatal(err)
		}
	}
	link(filepath.Join(clone, "skills/one"), ".agents/skills/one")
	link("../../.agents/skills/one", ".claude/skills/one")
	link(filepath.Join(b.home, ".agents/skills"), ".cursor/skills")
	b.says(b.must("repokit", "skills"), "Claude Code  1 skills", "1 skills in use, up to date")

	up.commit("skills/two/SKILL.md", "---\nname: two\ndescription: does another\n---\n", "two")
	b.fails([]string{"FAIL", "is 1 commits behind"}, "repokit", "skills")
	b.says(b.must("repokit", "skills", "--update"), "1 new commits", "new skill linked: ~/.agents/skills/two", "new skill linked: ~/.claude/skills/two")
	b.says(b.must("repokit", "skills"), "Cursor       2 skills", "2 skills in use, up to date")

	// a link that cannot be made does not hide that the clone moved
	up.commit("skills/three/SKILL.md", "---\nname: three\ndescription: a third\n---\n", "three")
	b.must("chmod", "555", filepath.Join(b.home, ".claude/skills"))
	b.fails([]string{"1 new commits", "FAIL  new skill not linked", "ln -s", "3 skills in use, up to date"}, "repokit", "skills", "--update")
	b.must("chmod", "755", filepath.Join(b.home, ".claude/skills"))
	b.must("ln", "-s", filepath.Join(clone, "skills/three"), filepath.Join(b.home, ".claude/skills/three"))

	// one that a person chose not to link is not linked for them
	b.must("rm", filepath.Join(b.home, ".claude/skills/two"))
	b.says(b.must("repokit", "skills", "--update"), "Claude Code does not have two")

	// work in progress in the clone is what every agent loads, and an update leaves it alone
	c := *b
	c.dir = clone
	c.must("git", "switch", "-q", "-c", "wip")
	c.write("skills/one/SKILL.md", "no head\n")
	up.commit("skills/two/SKILL.md", "---\nname: two\ndescription: better\n---\n", "two")
	b.fails([]string{"is on wip", "1 files with changes", "does not start with a --- block"}, "repokit", "skills")
	b.fails([]string{"was not updated: it is on wip"}, "repokit", "skills", "--update")
	b.says(c.read("skills/one/SKILL.md"), "no head")

	link(filepath.Join(clone, "skills/gone"), ".claude/skills/gone")
	b.fails([]string{"~/.claude/skills/gone  the link is broken"}, "repokit", "skills")
}

// A digest of the repo quotes the docs and names every file: nothing in it is a link or a use.
func TestGeneratedDocs(t *testing.T) {
	b := sandbox(t)
	b.write("package.json", `{"main":"src/index.ts"}`)
	b.write("src/index.ts", "")
	b.write("src/old.css", "")
	b.write("docs/REAL.md", "x\n")
	b.commit("docs/DIGEST.md", "[x](OTHER.md) `docs/GONE.md` src/old.css\n", "x")
	b.fails([]string{"FAIL docs  1 links", "docs/DIGEST.md:1  OTHER.md", "`linguist-generated` in .gitattributes"}, "repokit", "docs")
	for _, attribute := range []string{"linguist-generated", "linguist-generated=true"} {
		b.write(".gitattributes", "docs/DIGEST.md "+attribute+"\n")
		b.silent(b.must("repokit", "docs"), "DIGEST")
		out := b.must("repokit", "orphans")
		b.says(out, "src/old.css")
		b.silent(out, "DIGEST")
	}
	b.write("docs/NEW.md", "[x](GONE.md)\n") // git does not know it yet
	b.write(".gitattributes", "docs/DIGEST.md linguist-generated\ndocs/NEW.md linguist-generated\n")
	b.silent(b.must("repokit", "docs"), "NEW.md")
	b.must("git", "add", "-A")
	b.commit("docs/REAL.md", "y\n", "x")
	b.must("git", "switch", "-qc", "feat")
	b.commit("docs/DIGEST.md", "[y](ANOTHER.md)\n", "x")
	b.silent(b.must("repokit", "gate", "main"), "ANOTHER")
	b.commit(".gitattributes", "docs/DIGEST.md linguist-generated\ndocs/NEW.md -linguist-generated\n", "x")
	b.says(b.must("repokit", "gate", "main"), "docs/NEW.md:1  GONE.md")
}
