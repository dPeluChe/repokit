package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// gh answers with these pull requests, or fails when there are none.
func (b *box) gh(prs ...string) {
	b.t.Helper()
	script := "#!/bin/sh\nexit 1\n"
	if len(prs) > 0 {
		script = "#!/bin/sh\ncat <<'EOF'\n[" + strings.Join(prs, ",") + "]\nEOF\n"
	}
	dir := filepath.Join(b.home, "gh")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		b.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o755); err != nil {
		b.t.Fatal(err)
	}
	b.env = append(b.env, "PATH="+dir+string(os.PathListSeparator)+binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// branch has one commit of its own, and main is checked out again.
func (b *box) branch(name string) (sha string) {
	b.t.Helper()
	b.must("git", "switch", "-q", "-c", name, "main")
	b.commit(strings.ReplaceAll(name, "/", "-")+".txt", name+"\n", name)
	b.must("git", "switch", "-q", "main")
	return strings.TrimSpace(b.must("git", "rev-parse", name))
}

func pr(n int, state, branch, sha, base string) string {
	return fmt.Sprintf(`{"number":%d,"state":%q,"headRefName":%q,"headRefOid":%q,"baseRefName":%q}`, n, state, branch, sha, base)
}

// untouched makes a worktree look like nobody used it for days.
func (b *box) untouched(folder string) {
	b.t.Helper()
	c := *b
	c.dir = folder
	git := strings.TrimSpace(c.must("git", "rev-parse", "--absolute-git-dir"))
	old := time.Now().Add(-10 * 24 * time.Hour)
	for _, f := range []string{"index", "HEAD", "logs/HEAD"} {
		if err := os.Chtimes(filepath.Join(git, f), old, old); err != nil {
			b.t.Fatal(err)
		}
	}
}

func TestJanitorBranches(t *testing.T) {
	b := sandbox(t)
	b.commit("a.txt", "a\n", "x")
	squashed := b.branch("fix/squashed")
	b.branch("fix/moved")
	behind := b.branch("fix/behind")
	b.must("git", "switch", "-q", "fix/behind")
	b.commit("more.txt", "more\n", "x")
	head := strings.TrimSpace(b.must("git", "rev-parse", "HEAD"))
	b.must("git", "switch", "-q", "main")
	b.must("git", "branch", "-f", "fix/behind", behind)
	b.must("git", "branch", "review-copy", squashed)
	b.must("git", "branch", "fix/inside")
	b.must("git", "branch", "prod")
	b.must("git", "tag", "fix/squashed") // the same name as the branch
	b.must("git", "branch", "stack")
	prs := []string{
		pr(1, "MERGED", "fix/squashed", squashed, "main"), pr(2, "MERGED", "fix/moved", "0000000000000000000000000000000000000000", "main"),
		pr(3, "MERGED", "fix/behind", head, "main"), pr(4, "OPEN", "fix/open", b.branch("fix/open"), "stack"),
		pr(5, "CLOSED", "fix/closed", b.branch("fix/closed"), "main"), pr(6, "MERGED", "fix/epic", b.branch("fix/epic"), "epic"),
	}
	b.branch("fix/lonely")
	b.gh(prs...)
	out := b.must("repokit", "janitor")
	b.says(out, "11 branches and 0 extra worktrees, compared with main",
		"main branch (4)", "fix/squashed  PR #1 merged", "review-copy  PR #1 merged", "fix/behind  PR #3 merged", "fix/inside  every commit is in main",
		"lose something (4)", "fix/moved  it has commits that PR #2 did not merge", "fix/closed  PR #5 was closed without a merge",
		"fix/epic  PR #6 went into epic, not into main", "fix/lonely  commits in no PR and not in main: 1",
		"they stay (3)", "fix/open  PR #4 is open", "prod  by its name, a deploy reads it", "stack  PR #4 is open against it",
		"Nothing changed", "main branch: 4")
	b.says(b.must("git", "branch"), "fix/squashed", "fix/inside")

	b.says(b.must("repokit", "janitor", "--apply"), "Deleted branches: 4.", "deleted-branches.txt")
	left := b.must("git", "branch", "--format=%(refname:short)")
	if want := "fix/closed\nfix/epic\nfix/lonely\nfix/moved\nfix/open\nmain\nprod\nstack\n"; left != want {
		t.Errorf("left:\n%s", left)
	}
	undo := b.read(".git/repokit/deleted-branches.txt")
	b.says(undo, "git branch 'fix/squashed' "+squashed+"  # PR #1 merged")
	b.must("sh", "-c", "grep squashed .git/repokit/deleted-branches.txt | sh")
	b.must("git", "rev-parse", "--verify", "refs/heads/fix/squashed")
}

// A branch that another one was built on has its commits in the pull request of that one.
func TestJanitorKnowsABranchInsideAnother(t *testing.T) {
	b := sandbox(t)
	b.commit("a.txt", "a\n", "x")
	base, closed := b.branch("fix/base"), b.branch("fix/closed")
	b.branch("fix/apart")
	b.must("git", "switch", "-q", "-c", "feat/top", "fix/base")
	b.must("git", "merge", "-q", "--no-edit", "fix/closed")
	b.commit("top.txt", "x\n", "x")
	top := strings.TrimSpace(b.must("git", "rev-parse", "HEAD"))
	b.must("git", "switch", "-q", "-c", "fix/more", "fix/base")
	b.commit("more.txt", "x\n", "x")
	b.must("git", "switch", "-q", "main")

	gone := pr(4, "MERGED", "old", "1111111111111111111111111111111111111111", "main") // its commits are not in this clone
	b.gh(gone, pr(5, "CLOSED", "fix/closed", closed, "main"), pr(7, "OPEN", "feat/top", top, "main"))
	b.says(b.must("repokit", "janitor"), "fix/base  commits in no PR", "fix/closed  PR #5 was closed")
	b.gh(gone, pr(5, "CLOSED", "fix/closed", closed, "main"), pr(7, "MERGED", "feat/top", top, "main"))
	b.says(b.must("repokit", "janitor", "--apply"), "main branch (3)", "fix/base  PR #7 has its commits, and is merged", "fix/closed  PR #7 has its commits",
		"feat/top  PR #7 merged", "fix/apart  commits in no PR", "fix/more  commits in no PR", "Deleted branches: 3.")
	b.says(b.read(".git/repokit/deleted-branches.txt"), "git branch 'fix/base' "+base)
}

// The work of one branch went in through two other pull requests: only the titles say so.
func TestJanitorClues(t *testing.T) {
	b := sandbox(t)
	b.commit("a.txt", "a\n", "x")
	b.remote()
	b.must("git", "switch", "-q", "-c", "feat/split")
	for _, title := range []string{"feat: one", "feat: two", "fix: three", "never sent"} {
		b.commit(strings.ReplaceAll(title, ": ", "-")+".txt", title+"\n", title)
	}
	b.must("git", "switch", "-q", "main")
	b.commit("p1.txt", "1\n", "feat: the first part (#21)\n\n* feat: one\n\n* feat: two\n")
	b.commit("p2.txt", "2\n", "fix: three (#22)")
	b.must("git", "push", "-q", "origin", "main")
	b.branch("fix/alone")

	landed, again, open := b.branch("fix/landed"), b.branch("fix/again"), b.branch("fix/open")
	b.must("git", "push", "-q", "origin", "fix/landed", "fix/again", "fix/open", "fix/alone", "fix/landed:prod")
	b.gh(pr(1, "MERGED", "fix/landed", landed, "main"), pr(2, "MERGED", "fix/again", "2222222222222222222222222222222222222222", "main"), pr(3, "OPEN", "fix/open", open, "main"))
	out := b.must("repokit", "janitor", "--apply")
	b.says(out, "feat/split  commits in no PR and not in main: 4. Their titles that are in main: 3 of 4 (#21, #22),",
		"fix/alone  commits in no PR and not in main: 1, last commit",
		"a person runs or approves these (1)", "git push origin --delete 'fix/landed'  # PR #1 merged; it was at "+landed[:8], "Deleted branches: 1.")
	b.silent(out, "--delete 'fix/again'", "--delete 'fix/open'", "--delete 'prod'")
	b.says(b.must("git", "ls-remote", "--heads", "origin"), again, "refs/heads/fix/landed")
}

// The files prove it with no pull request at all, unless it was the branch that took them from main.
func TestJanitorSameFiles(t *testing.T) {
	b := sandbox(t)
	b.commit("a.txt", "a\n", "x")
	later := func(minutes int, args ...string) {
		b.must("env", append([]string{fmt.Sprintf("GIT_COMMITTER_DATE=@%d +0000", time.Now().Add(time.Duration(minutes)*time.Minute).Unix()), "git", "commit", "-q"}, args...)...)
	}
	b.must("git", "switch", "-q", "-c", "feat/squashed")
	b.commit("one.txt", "1\n", "one")
	b.commit("two.txt", "2\n", "two")
	b.must("git", "switch", "-q", "-c", "fix/undone", "main")
	b.commit("idea.txt", "an idea\n", "idea")
	b.must("git", "revert", "--no-edit", "HEAD")
	b.must("git", "switch", "-q", "main")
	later(1, "--allow-empty", "-m", "deploy again") // the files of fix/undone, and not its work
	b.must("git", "merge", "-q", "--squash", "feat/squashed")
	later(2, "-m", "all in one")
	landed := strings.TrimSpace(b.must("git", "rev-parse", "HEAD"))
	b.write("later.txt", "x\n")
	b.must("git", "add", ".")
	later(3, "-m", "later")
	b.must("git", "switch", "-q", "-c", "feat/covered", "feat/squashed")
	b.commit("work.txt", "only here\n", "work")
	b.must("git", "rm", "-q", "work.txt")
	b.must("git", "checkout", "main", "--", ".")
	later(4, "-m", "take main")
	b.must("git", "switch", "-q", "main")
	later(5, "--amend", "--no-edit") // the same files, and now newer than that branch
	b.must("git", "worktree", "add", "-q", "--detach", filepath.Join(b.home, "copy"), "feat/squashed")
	b.untouched(filepath.Join(b.home, "copy"))
	b.gh()
	b.says(b.must("repokit", "janitor", "--apply"), "main branch (2)", "feat/squashed  the same files as "+landed[:8]+" in main",
		"copy  the same files as "+landed[:8], "fix/undone  commits that are not in main: 2",
		"feat/covered  the same files as ", "and its commits also changed files that it has again as they were: 1, such as work.txt", "Deleted branches: 1.")
}

// A repo that works with no pull requests has branches left on GitHub too.
func TestJanitorRemoteWithNoPulls(t *testing.T) {
	b := sandbox(t)
	b.commit("a.txt", "a\n", "x")
	b.remote()
	b.must("git", "push", "-q", "origin", "main")
	b.branch("feat/direct")
	b.must("git", "merge", "-q", "--squash", "feat/direct")
	b.must("env", fmt.Sprintf("GIT_COMMITTER_DATE=@%d +0000", time.Now().Add(time.Minute).Unix()), "git", "commit", "-q", "-m", "direct")
	b.must("git", "branch", "feat/started") // equal to main, and somebody can be about to work there
	b.must("git", "push", "-q", "origin", "main", "feat/direct", "feat/started")
	const left = "git push origin --delete 'feat/direct'  # the same files as "
	b.gh("")
	out := b.must("repokit", "janitor")
	b.says(out, "their work is in the main branch", left)
	b.silent(out, "--delete 'feat/started'")
	b.gh()
	b.silent(b.must("repokit", "janitor"), left)
}

func TestJanitorWithoutGitHub(t *testing.T) {
	b := sandbox(t)
	b.commit("a.txt", "a\n", "x")
	b.branch("fix/squashed")
	b.must("git", "branch", "fix/inside")
	b.gh()
	out := b.must("repokit", "janitor")
	b.says(out, "pull requests could not be read", "fix/squashed  commits that are not in main: 1, and its PR is unknown", "main branch (1)", "fix/inside")
	b.says(b.must("repokit", "janitor", "--apply"), "Deleted branches: 1.")
	b.must("git", "rev-parse", "--verify", "refs/heads/fix/squashed")
	b.fails([]string{"unexpected"}, "repokit", "janitor", "--aply")
}

func TestJanitorWorktrees(t *testing.T) {
	b := sandbox(t)
	b.commit("a.txt", "a\n", "x")
	b.commit(".gitignore", ".env*\nnode_modules/\n", "x")
	at := func(name string) string { return filepath.Join(b.home, "wt-"+name) }
	for _, name := range []string{"free", "edited", "new", "env", "recent", "gone", "locked"} {
		b.must("git", "worktree", "add", "-q", "-b", name, at(name))
	}
	b.must("git", "worktree", "add", "-q", "--detach", at("detached"))
	b.must("git", "worktree", "lock", at("locked"))
	put := func(name, file string) {
		c := *b
		c.dir = at(name)
		c.write(file, "x\n")
	}
	b.must("git", "config", "--global", "status.showUntrackedFiles", "no") // it must not hide what would be lost
	put("free", "node_modules/x/.env")
	put("free", ".env.example")
	put("edited", "a.txt")
	put("new", "notes/a.txt")
	put("new", "notes/b.txt")
	put("env", "apps/web/.env.local")
	for _, name := range []string{"free", "edited", "new", "env", "detached"} {
		b.untouched(at(name))
	}
	if err := os.RemoveAll(at("gone")); err != nil {
		t.Fatal(err)
	}
	b.gh(pr(1, "OPEN", "other", "1", "main"))
	out := b.must("repokit", "janitor")
	b.says(out, "7 branches and 8 extra worktrees", "main branch (3)",
		"wt-free (free)  every commit is in main", "wt-detached  every commit is in main", "wt-gone (gone)  its folder is gone; the commits: every commit is in main",
		"wt-edited (edited)  files changed and not committed: 1", "wt-new (new)  new files that are not in git: 2",
		"wt-env (env)  apps/web/.env.local would go with it", "wt-recent (recent)  used today", "wt-locked (locked)  locked",
		"git worktree remove '"+at("free")+"'", "git worktree remove '"+at("detached")+"'", "git worktree remove '"+at("gone")+"'")
	b.silent(out, "remove '"+at("env"), "--apply")
	b.must("repokit", "janitor", "--apply")
	b.says(b.must("git", "branch"), "free", "gone")
	// from inside a worktree, that one is where the person stands
	c := *b
	c.dir = at("free")
	b.silent(c.must("repokit", "janitor"), "wt-free", " free ")
}

// None of this is in git status, and `git worktree remove` deletes it without a question.
func TestJanitorSeesWhatStatusDoesNot(t *testing.T) {
	b := sandbox(t)
	for _, n := range []string{"1", "2", "3", "4", "5"} {
		b.commit("a.txt", n+"\n", "x")
	}
	b.must("git", "update-index", "--add", "--cacheinfo", "160000,"+strings.TrimSpace(b.must("git", "rev-parse", "HEAD"))+",sub")
	b.must("git", "commit", "-qm", "sub")
	at := func(name string) *box {
		c := *b
		c.dir = filepath.Join(b.home, "wt-"+name)
		return &c
	}
	names := []string{"bisect", "rebase", "lost", "staged", "sub", "skip", "assume", "free"}
	for _, name := range names {
		b.must("git", "worktree", "add", "-q", "--detach", at(name).dir)
	}
	for _, name := range []string{"bisect", "lost"} {
		at(name).must("git", "bisect", "start", "HEAD", "HEAD~5")
	}
	c := at("rebase")
	c.env = append(slices.Clone(c.env), "GIT_SEQUENCE_EDITOR=sed -i.bak s/^pick/edit/")
	c.must("git", "rebase", "-q", "-i", "HEAD~2")
	at("staged").write("new.txt", "mine\n")
	at("staged").must("git", "add", "new.txt")
	at("sub").write("sub/work.txt", "x\n")
	at("skip").must("git", "update-index", "--skip-worktree", "a.txt")
	at("skip").write("a.txt", "mine\n")
	at("assume").must("git", "update-index", "--assume-unchanged", "a.txt")
	at("assume").write("a.txt", "mine\n")
	for _, name := range names {
		b.untouched(at(name).dir)
	}
	for _, name := range []string{"lost", "staged"} {
		if err := os.RemoveAll(at(name).dir); err != nil {
			t.Fatal(err)
		}
	}
	b.gh()
	out := b.must("repokit", "janitor")
	b.says(out, "main branch (1)", "wt-bisect  in the middle of a bisect", "wt-rebase  in the middle of a rebase", "wt-lost  in the middle of a bisect",
		"wt-staged  its folder is gone, with files staged and not committed: 1",
		"wt-sub  the submodule sub has files", "wt-skip  a.txt is marked", "wt-assume  a.txt is marked", "git worktree remove '"+at("free").dir+"'")
	if n := strings.Count(out, "git worktree remove"); n != 1 {
		t.Fatalf("%d worktrees to remove, want 1:\n%s", n, out)
	}
	// what git exports to an alias or a hook must not change the answer
	hook := *b
	git := filepath.Join(b.dir, ".git")
	hook.env = append(slices.Clone(b.env), "GIT_DIR="+git, "GIT_WORK_TREE="+b.dir, "GIT_INDEX_FILE="+filepath.Join(git, "index"))
	if again := hook.must("repokit", "janitor"); again != out {
		t.Fatalf("with git's variables set:\n%s\nwithout them:\n%s", again, out)
	}
}

func TestJanitorSaysWhatGitDidNotDelete(t *testing.T) {
	b := sandbox(t)
	b.commit("a.txt", "a\n", "x")
	b.must("git", "branch", "fix/one")
	b.must("git", "branch", "fix/two")
	b.gh()
	// a lock is what another git leaves while it writes that branch
	b.write(".git/refs/heads/fix/two.lock", "")
	b.says(b.must("repokit", "janitor", "--apply"), "Deleted branches: 1.", "Not deleted: 1", "fix/two  ")
	b.silent(b.must("git", "branch"), "fix/one")
}
