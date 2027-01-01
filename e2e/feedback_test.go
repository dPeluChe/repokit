package e2e

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFeedback(t *testing.T) {
	b := sandbox(t)
	b.write("k.txt", token)
	b.must("git", "add", ".")
	b.fails([]string{"BLOCKED secrets"}, "git", "commit", "-m", "x")
	b.says(b.must("repokit", "feedback", "it blocked a value that is not a secret"), "Saved as number 1", "not sent anywhere", "With it goes what `repokit hook pre-commit`")
	b.silent(b.must("repokit", "feedback", "something else is slow"), "With it goes")
	b.must("repokit", "feedback", "done", "2", "only for this test")
	b.fails(nil, "git", "commit", "-m", "x")
	b.must("git", "rm", "-q", "--cached", "k.txt")
	b.must("rm", "k.txt")
	b.commit("ok.txt", "x\n", "it passes now")
	b.silent(b.must("repokit", "feedback", "and this came later"), "With it goes")
	b.must("repokit", "feedback", "done", "3", "only for this test")
	c := sandbox2(b, "other")
	c.says(c.must("repokit", "feedback", "the push was slow"), "number 4")
	b.fails([]string{"possible secret"}, "repokit", "feedback", "my key is "+token)
	b.fails([]string{"in quotes"}, "repokit", "feedback", "two", "words")
	b.fails([]string{"does not say much"}, "repokit", "feedback", "lst")

	out := b.must("repokit", "feedback", "list")
	b.says(out, "1  ", "repo  repokit 1.0.0", "it had just stopped this:", "repokit hook pre-commit", "4  ", "other", "2 open")
	b.silent(out, token)
	b.fails([]string{"what to tell who reported it"}, "repokit", "feedback", "done", "1")
	b.fails([]string{"possible secret"}, "repokit", "feedback", "done", "1", "it was "+token)
	b.must("repokit", "feedback", "done", "1", "fixed in 1.0.1")
	b.fails([]string{"no feedback number 9"}, "repokit", "feedback", "done", "9", "it is fixed")
	out = b.must("repokit", "feedback", "list")
	b.says(out, "the push was slow", "1 open")
	b.silent(out, "not a secret")
	b.says(b.must("repokit", "feedback", "list", "--all"), "not a secret", "done 20", "fixed in 1.0.1")
}

func TestFeedbackKeepsTheBlockItDoesNotTake(t *testing.T) {
	b := sandbox(t)
	b.write(".repokit.yml", "checks: {lint: exit 1, other: exit 0, leak: 'cat k.txt; exit 1'}\n")
	b.fails(nil, "repokit", "run", "lint")
	b.must("repokit", "run", "other")
	b.says(b.must("repokit", "feedback", "the lint is wrong"), "With it goes what `repokit run lint`")

	b.write("k.txt", "a.ts:1:1: error: "+token+"\n")
	b.fails(nil, "repokit", "run", "leak")
	b.silent(b.must("repokit", "feedback", "the lint printed something odd"), "With it goes")
	if !b.has(".git/repokit/last-block.txt") {
		t.Error("the only copy is gone")
	}
	b.commit("a.txt", "x\n", "x")
	b.must("repokit", "gate", "--all") // another command, and it blocks nothing
	if !b.has(".git/repokit/last-block.txt") {
		t.Error("gate --all took the last block away")
	}
	b.silent(b.must("repokit", "feedback", "list"), token)
}

func TestFeedbackIsAThread(t *testing.T) {
	app := sandbox(t)
	app.commit("a.txt", "x\n", "x")
	keeper, other := sandbox2(app, "keeper"), sandbox2(app, "third")
	keeper.must("git", "remote", "add", "origin", "https://github.com/dPeluChe/repokit.git")
	start := func(b *box, session string) string {
		return b.tell("SessionStart", fields{"source": "resume", "session_id": session})
	}
	app.quiet("nobody said anything", start(app, "a0"))

	app.must("repokit", "feedback", "the note is confusing")
	app.quiet("its own feedback", start(app, "a1"))
	other.quiet("not its feedback", start(other, "o1"))
	keeper.says(start(keeper, "k1"), "1 open feedback for this repo", "`repokit feedback list dPeluChe/repokit`")
	keeper.quiet("already told", keeper.tell("PreToolUse", fields{"session_id": "k1", "tool_name": "Bash", "tool_input": fields{"command": "ls"}}))

	app.says(keeper.must("repokit", "feedback", "reply", "1", "which note was it?"), "next session in repo will be told")
	out := start(app, "a2")
	app.says(out, "`repokit feedback show 1`")
	app.silent(out, "which note")
	other.must("repokit", "feedback", "show", "1")
	app.says(start(app, "a3"), "show 1") // somebody else read it

	// a worktree of the same clone is the same reporter
	tree := *app
	tree.dir = filepath.Join(app.home, "tree")
	app.must("git", "worktree", "add", "-q", tree.dir)
	tree.says(tree.must("repokit", "feedback", "show", "1"), "the note is confusing", "keeper: which note was it?", "repokit feedback reply 1")
	app.quiet("read already", start(app, "a4"))

	app.must("repokit", "feedback", "reply", "1", "the one on push")
	keeper.must("repokit", "feedback", "reply", "1", "and with which version?")
	app.must("repokit", "feedback", "reply", "1", "one more thing, written before reading")
	app.says(start(app, "a4b"), "show 1")
	app.must("repokit", "feedback", "show", "1")
	keeper.must("repokit", "feedback", "done", "1", "it names the file since 1.0.1")
	keeper.quiet("solved", start(keeper, "k2"))
	moved := filepath.Join(app.home, "moved")
	app.must("mv", app.dir, moved)
	app.dir = moved
	app.says(start(app, "a5"), "show 1")
	app.says(app.must("repokit", "feedback", "show", "1"), "done 20", "since 1.0.1")
	app.quiet("read the end", start(app, "a6"))

	app.must("repokit", "feedback", "reply", "1", "it still does not")
	keeper.says(start(keeper, "k3"), "1 open feedback")
	keeper.write(".repokit.yml", "off: [agent-notes]\n")
	keeper.quiet("turned off", start(keeper, "k4"))
}

func TestFeedbackAboutASkill(t *testing.T) {
	b := sandbox(t)
	clone := sandbox2(b, "clone")
	clone.commit("skills/one/SKILL.md", "---\nname: one\ndescription: does one thing\n---\n", "one")
	clone.must("git", "remote", "add", "origin", "git@github.com:somebody/skills.git")
	b.write("../.agents/skills/copied/SKILL.md", "---\nname: copied\ndescription: x\n---\n")
	b.must("ln", "-s", filepath.Join(clone.dir, "skills/one"), filepath.Join(b.home, ".agents/skills/one"))
	b.fails([]string{`has a skill named "noe"`}, "repokit", "feedback", "--skill", "noe", "it asked twice")
	b.fails([]string{"name the skill"}, "repokit", "feedback", "--skill", "one")
	b.must("repokit", "feedback", "--skill", "one", "it asked twice")
	b.says(b.must("repokit", "feedback", "--skill", "copied", "it needs a step"), "copied is a copy", "A session in this repo")
	outside := *b
	outside.dir = b.home
	outside.says(outside.must("repokit", "feedback", "--skill", "copied", "it needs another step"), "Nothing here will say", "show 3")
	b.must("repokit", "feedback", "done", "3", "the same as the other")
	b.must("repokit", "feedback", "the push was slow")

	sha := clone.must("git", "rev-parse", "--short", "HEAD")
	out := b.must("repokit", "feedback", "list", "one")
	b.says(out, "repo  one "+sha[:7], "it asked twice", "1 open")
	b.silent(out, "needs a step", "slow")
	b.says(b.must("repokit", "feedback", "list"), "copied", "3 open")
	b.says(clone.tell("SessionStart", fields{"source": "startup"}), "1 open feedback for this repo", "list somebody/skills`")
	b.says(b.must("repokit", "feedback", "list", "somebody/skills"), "it asked twice", "1 open")

	clone.must("git", "remote", "remove", "origin")
	spaced := *clone
	spaced.dir = filepath.Join(b.home, "my skills")
	clone.must("mv", clone.dir, spaced.dir)
	b.must("ln", "-sfn", filepath.Join(spaced.dir, "skills/one"), filepath.Join(b.home, ".agents/skills/one"))
	b.must("repokit", "feedback", "--skill", "one", "a third one")
	b.says(spaced.tell("SessionStart", fields{"source": "startup", "session_id": "s2"}), "1 open feedback", "list 'my skills'`")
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
