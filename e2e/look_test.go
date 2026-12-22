package e2e

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSetup(t *testing.T) {
	b := sandbox(t)
	b.says(b.must("repokit", "setup"), "blocks secrets", "No known project here", "keep:", "repokit run")
	b.write("api/go.mod", "module x\n")
	b.write("web/package.json", `{"scripts":{"lint":"true"}}`)
	b.says(b.must("repokit", "setup"), "Found here, from api (go), web (node)", "lint-web:", "run: cd web && npm run lint", "when: web/**")
	if b.has(".repokit.yml") {
		t.Error("setup wrote a file")
	}
	b.says(b.must("repokit", "init"), "nobody ran them yet", "push: [lint-api, lint-web")
	b.says(b.must("repokit", "run", "lint-web"), "repokit ok")

	b.write("package.json", `{"scripts":{"lint":"true"}}`)
	b.write(".repokit.yml", "checks: {lint: 'true'}\n")
	b.says(b.must("repokit", "setup"), "already has .repokit.yml: lint", "without a check: api")
}

func TestPushSaysThereIsNoConfigOnceADay(t *testing.T) {
	b := sandbox(t)
	b.remote()
	b.commit("notes.md", "x\n", "x")
	b.silent(b.must("git", "push"), "repokit setup")
	b.commit("a.ts", "let a = 1\n", "x")
	b.says(b.must("git", "push"), "note checks  no lint or test ran", "repokit setup")
	b.commit("a.ts", "let a = 2\n", "x")
	b.silent(b.must("git", "push"), "repokit setup")
}

func TestFeedback(t *testing.T) {
	b := sandbox(t)
	b.write("k.txt", token)
	b.must("git", "add", ".")
	b.fails([]string{"BLOCKED secrets"}, "git", "commit", "-m", "x")
	b.says(b.must("repokit", "feedback", "it blocked a value that is not a secret"), "Saved as number 1", "not sent anywhere")
	b.must("rm", "k.txt")
	c := sandbox2(b, "other")
	c.says(c.must("repokit", "feedback", "the push was slow"), "number 2")
	b.fails([]string{"possible secret"}, "repokit", "feedback", "my key is "+token)
	b.fails([]string{"in quotes"}, "repokit", "feedback", "two", "words")
	b.fails([]string{"does not say much"}, "repokit", "feedback", "lst")

	out := b.must("repokit", "feedback", "list")
	b.says(out, "1  ", "repo  repokit 1.0.0", "it had just stopped this:", "repokit hook pre-commit", "2  ", "other", "2 open")
	b.silent(out, token)
	b.must("repokit", "feedback", "done", "1")
	b.fails([]string{"no feedback number 9"}, "repokit", "feedback", "done", "9")
	out = b.must("repokit", "feedback", "list")
	b.says(out, "the push was slow", "1 open")
	b.silent(out, "not a secret")
	b.says(b.must("repokit", "feedback", "list", "--all"), "not a secret", "done 20")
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
	b.silent(out, "src/a.ts")
	b.write(".repokit.yml", "keep: [src/old.ts]\n")
	b.write("docs/GUIDE.md", "`npm run nope`\n")
	b.write("package.json", `{"main":"src/index.ts","scripts":{"dev":"x"}}`)
	b.says(b.must("repokit", "orphans"), "somebody names every file")
	b.says(b.must("repokit", "docs"), "note  1 commands", "docs/GUIDE.md:1  npm run nope", "repokit ok")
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
	b.says(out, "note doc-links", "README.md:1  docs/B.md", "README.md:2  npm run dev", "docs/E.md:1  src/c.txt", "note orphans", "  src/a.ts", "  src/link.ts", "PASS")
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

func TestFeedbackFileWithABadLine(t *testing.T) {
	b := sandbox(t)
	b.must("repokit", "feedback", "the first one")
	f, err := os.OpenFile(filepath.Join(b.home, ".config/repokit/feedback.jsonl"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("not json\n")
	_ = f.Close()
	b.says(b.must("repokit", "feedback", "the first one"), "number 3")
	b.says(b.must("repokit", "feedback", "list"), "the first one", "line 2 of the file cannot be read", "3 open")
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
