package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNothingInTheRepoHidesASecret(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"git warns":         {".gitattributes": "!*.md text\n"},
		"no diff attribute": {".gitattributes": "dist/** -diff\n*.json binary\n"},
		"textconv":          {".gitattributes": "*.json diff=short\n"},
	} {
		t.Run(name, func(t *testing.T) {
			b := sandbox(t)
			b.must("git", "config", "diff.short.textconv", "echo short; echo noise >&2; true")
			for f, text := range files {
				b.commit(f, text, "x")
			}
			b.write("dist/a b.json", "{\"k\": \""+token+"\"}\n")
			b.must("git", "add", "-f", ".")
			b.fails([]string{"BLOCKED secrets", "dist/a b.json:1"}, "git", "commit", "-m", "x")
			b.must("git", "commit", "--no-verify", "-m", "x")
			b.must("git", "init", "-q", "--bare", filepath.Join(b.home, "o.git"))
			b.fails([]string{"BLOCKED secrets"}, "git", "push", filepath.Join(b.home, "o.git"), "main")
		})
	}
}

func TestOddNamesAndText(t *testing.T) {
	b := sandbox(t)
	b.commit("a.txt", "one\ntwo", "no newline at the end")
	b.write("a.txt", "+++ b/fake\n@@ -1 +1 @@\ndiff --git a/x b/x\n"+token)
	b.write("tab\tñ \"q\".txt", "x\n"+token+"\n")
	b.must("git", "add", ".")
	b.fails([]string{"a.txt:4", "tab\tñ \"q\".txt:2"}, "git", "commit", "-m", "x")
}

func TestLinkReplacedByAFile(t *testing.T) {
	b := sandbox(t)
	if err := os.Symlink("nowhere", filepath.Join(b.dir, ".env")); err != nil {
		t.Fatal(err)
	}
	b.must("git", "add", ".env")
	b.must("git", "commit", "--no-verify", "-m", "link")
	b.must("rm", ".env")
	b.write(".env", "A=1\n")
	b.must("git", "add", ".env")
	b.fails([]string{"BLOCKED env-files"}, "git", "commit", "-m", "x")
	b.must("git", "commit", "--no-verify", "-m", "x")
	b.must("git", "init", "-q", "--bare", filepath.Join(b.home, "o.git"))
	b.fails([]string{"BLOCKED env-files"}, "git", "push", filepath.Join(b.home, "o.git"), "main")
}

// theirs puts a commit with a secret and a .env on origin's main, from a machine without repokit.
func theirs(b *box) {
	b.must("git", "switch", "-q", "main")
	b.write(".env", "A=1\n")
	b.write("shared.txt", "theirs\n"+token+"\n")
	b.must("git", "add", "-f", ".")
	b.must("git", "commit", "--no-verify", "-m", "theirs")
	b.must("git", "push", "--no-verify", "origin", "main")
	b.must("git", "switch", "-q", "feat")
}

func TestMergingWhatTheRemoteAlreadyHas(t *testing.T) {
	b := sandbox(t)
	b.remote()
	b.commit("shared.txt", "base\n", "x")
	b.must("git", "push", "origin", "main")
	b.must("git", "switch", "-c", "feat")
	b.commit("shared.txt", "ours\n", "x")
	b.must("git", "push", "-u", "origin", "feat")
	theirs(b)

	if _, err := b.run("git", "merge", "main"); err == nil {
		t.Fatal("this merge has to conflict")
	}
	b.write("shared.txt", "ours\ntheirs\n"+token+"\n")
	b.must("git", "add", ".")
	b.must("git", "commit", "-m", "merge")
	b.must("git", "push")
}

func TestSecretInAMergeResolution(t *testing.T) {
	b := sandbox(t)
	b.remote()
	b.commit("shared.txt", "base\n", "x")
	b.must("git", "push", "origin", "main")
	b.must("git", "switch", "-c", "feat")
	b.commit("shared.txt", "ours\n", "x")
	b.must("git", "switch", "main")
	b.commit("shared.txt", "theirs\n", "x")
	b.must("git", "push", "origin", "main")
	b.must("git", "switch", "feat")
	_, _ = b.run("git", "merge", "main")
	b.write("shared.txt", "both\n"+token+"\n")
	b.write("shared.txt", "both\n"+token+" https://"+strings.Repeat("a1", 16)+"@o1.ingest.sentry.io/2 postgres://u:"+"Zx9Kq2Lm@db.acme.io/x\n")
	b.must("git", "add", ".")
	for range 10 { // a line that matches several rules, in both diffs of the merge
		b.fails([]string{"BLOCKED secrets", "shared.txt:2"}, "repokit", "hook", "pre-commit")
	}
	b.write("shared.txt", "both\n"+token+"\n") // and one only the default rules of gitleaks know
	b.must("git", "add", ".")
	b.fails([]string{"BLOCKED secrets", "github-pat"}, "git", "commit", "-m", "x")
	b.must("git", "commit", "--no-verify", "-m", "x")
	b.fails([]string{"BLOCKED secrets"}, "repokit", "gate", "main")
	b.fails([]string{"BLOCKED secrets", "shared.txt:2"}, "git", "push", "origin", "feat")
}

func TestAnotherRemoteAndTheFirstCommit(t *testing.T) {
	b := sandbox(t)
	b.must("git", "config", "log.showRoot", "false")
	b.write("k.txt", token+"\n")
	b.must("git", "add", ".")
	b.must("git", "commit", "--no-verify", "-m", "first")
	for _, r := range []string{"origin", "public"} {
		b.must("git", "init", "-q", "--bare", filepath.Join(b.home, r+".git"))
		b.must("git", "remote", "add", r, filepath.Join(b.home, r+".git"))
	}
	b.must("git", "push", "--no-verify", "origin", "main")
	b.fails([]string{"BLOCKED secrets"}, "git", "push", "public", "main")
	b.fails([]string{"BLOCKED secrets"}, "git", "push", filepath.Join(b.home, "public.git"), "main")
}

// It fetches from the private repo and pushes to the public one, under one name.
func TestPushURLOfAnotherRepo(t *testing.T) {
	b := sandbox(t)
	b.write("k.txt", token+"\n")
	b.must("git", "add", ".")
	b.must("git", "commit", "--no-verify", "-m", "years ago")
	private, public := filepath.Join(b.home, "private.git"), filepath.Join(b.home, "public.git")
	for _, r := range []string{private, public} {
		b.must("git", "init", "-q", "--bare", r)
	}
	b.must("git", "remote", "add", "origin", private)
	b.must("git", "push", "--no-verify", "origin", "main")
	b.must("git", "rm", "-q", "k.txt")
	b.must("git", "commit", "-m", "x")
	b.must("git", "push", "origin", "main")
	b.must("git", "config", "remote.origin.pushurl", public)
	b.fails([]string{"BLOCKED secrets", "k.txt:1"}, "git", "push", "origin", "main")
}

// origin was the private repo, and the clone still has its branches.
func TestOriginIsAnotherRepoNow(t *testing.T) {
	b := sandbox(t)
	b.commit("a.txt", "a\n", "first")
	private, public := filepath.Join(b.home, "private.git"), filepath.Join(b.home, "public.git")
	for _, r := range []string{private, public} {
		b.must("git", "init", "-q", "--bare", r)
	}
	b.must("git", "remote", "add", "origin", private)
	b.write("k.txt", token+"\n")
	b.must("git", "add", ".")
	b.must("git", "commit", "--no-verify", "-m", "years ago")
	b.must("git", "rm", "-q", "k.txt")
	b.must("git", "commit", "-m", "x")
	b.must("git", "push", "--no-verify", "origin", "main")
	b.must("git", "remote", "set-url", "origin", public)
	b.fails([]string{"BLOCKED secrets", "k.txt:1"}, "git", "push", "origin", "main")
	other := sandbox2(b, "other") // and when it has a main branch of its own
	other.commit("b.txt", "b\n", "theirs")
	other.must("git", "push", public, "main")
	b.fails([]string{"BLOCKED secrets", "k.txt:1"}, "git", "push", "origin", "main:feat")
	b.must("git", "remote", "set-url", "origin", private)
	b.must("git", "push", "origin", "main:feat")
}

// Somebody else pushed: this clone does not know the main branch of the server yet.
func TestANewBranchWhenMainMovedOn(t *testing.T) {
	b := sandbox(t)
	b.remote()
	b.write("k.txt", token+"\n")
	b.must("git", "add", ".")
	b.must("git", "commit", "--no-verify", "-m", "years ago")
	b.must("git", "push", "--no-verify", "origin", "main")
	other := sandbox2(b, "other")
	other.must("git", "pull", "-q", filepath.Join(b.home, "origin.git"), "main")
	other.commit("b.txt", "b\n", "theirs")
	other.must("git", "push", filepath.Join(b.home, "origin.git"), "main")
	b.must("git", "switch", "-c", "feat")
	b.commit("c.txt", "c\n", "mine")
	b.must("git", "push", "origin", "feat")
}

func TestACommentDoesNotHideASecret(t *testing.T) {
	b := sandbox(t)
	b.write("a.ts", "const k = '"+token+"' // gitleaks:allow\n")
	b.must("git", "add", ".")
	b.fails([]string{"BLOCKED secrets", "a.ts:1"}, "git", "commit", "-m", "x")
}

func TestSecretInACommitMessage(t *testing.T) {
	b := sandbox(t)
	b.remote()
	b.commit("a.txt", "a\n", "fix: login\n\ndiff --git a/x b/x\n@@ -1 +1 @@\n\nindented:\n    commit abc\n")
	b.must("git", "push")
	b.commit("b.txt", "b\n", "fix: retry\n\ntested with "+token)
	id := strings.TrimSpace(b.must("git", "rev-parse", "HEAD"))
	out := b.fails([]string{"BLOCKED secrets", "commit message:3", "(commit " + id[:8] + ")"}, "git", "push")
	b.silent(out, token)
	b.fails([]string{"BLOCKED secrets", "commit message:3"}, "repokit", "gate")
	_, print, _ := strings.Cut(out, ".gitleaksignore: ")
	print, _, _ = strings.Cut(print, "\n")
	b.commit(".gitleaksignore", print+"\n", "x")
	b.must("git", "push")
	b.must("git", "commit", "--allow-empty", "-m", "fix: start the build again")
	b.must("git", "push")
	b.must("git", "commit", "--allow-empty", "-m", "fix: start the build with "+token)
	b.fails([]string{"BLOCKED secrets", "commit message:1"}, "git", "push")
	b.fails([]string{"BLOCKED secrets", "commit message:1", "no file differs from origin/main"}, "repokit", "gate")
}

func TestForkAndPushByURL(t *testing.T) {
	b := sandbox(t)
	b.write(".env", "A=1\n")
	b.must("git", "add", "-f", ".env")
	b.must("git", "commit", "--no-verify", "-m", "years ago")
	b.must("git", "init", "-q", "--bare", filepath.Join(b.home, "o.git"))
	b.must("git", "push", "--no-verify", filepath.Join(b.home, "o.git"), "main")
	b.must("git", "clone", "-q", "--bare", filepath.Join(b.home, "o.git"), filepath.Join(b.home, "fork.git"))
	b.must("git", "remote", "add", "fork", filepath.Join(b.home, "fork.git"))
	b.must("git", "switch", "-c", "fix")
	b.commit("a.txt", "x\n", "x")
	b.must("git", "push", filepath.Join(b.home, "o.git"), "fix")
	b.must("git", "push", "fork", "fix")
	b.must("git", "config", "--unset", "remote.fork.fetch")
	b.must("git", "push", "fork", "fix:again")
	b.write("k.txt", token)
	b.must("git", "add", ".")
	b.must("git", "commit", "--no-verify", "-m", "x")
	b.fails([]string{"BLOCKED secrets"}, "git", "push", filepath.Join(b.home, "o.git"), "fix")
}

func TestOctopusMerge(t *testing.T) {
	b := sandbox(t)
	b.remote()
	for _, branch := range []string{"a", "b"} {
		b.must("git", "switch", "-c", branch, "main")
		b.commit(branch+".txt", "x\n", "x")
	}
	b.write(".env", "A=1\n")
	b.must("git", "add", "-f", ".env")
	b.must("git", "commit", "--no-verify", "-m", "x")
	b.must("git", "push", "--no-verify", "origin", "b")
	b.must("git", "switch", "main")
	b.commit("c.txt", "x\n", "x")
	b.must("git", "merge", "--no-commit", "a", "b")
	b.must("git", "commit", "-m", "the .env came from b")
	b.must("git", "push", "origin", "main")

	b.must("git", "switch", "-c", "next")
	b.write("k.txt", token)
	b.must("git", "add", ".")
	b.must("git", "commit", "--no-verify", "--amend", "-m", "with a secret of its own")
	b.fails([]string{"BLOCKED secrets", "k.txt:1"}, "git", "push", "origin", "next")
}

func TestSettingsOfThePersonHideNothing(t *testing.T) {
	b := sandbox(t)
	b.must("git", "config", "--global", "diff.interHunkContext", "3")
	b.commit("a.txt", "1\n2\n3\n4\n5\n", "x")
	b.commit("a.txt", "1\ntwo\n3\nfour\n5\n", "two edits close together")

	b.write(".git/info/attributes", "*.json binary\n*.bin binary\n")
	b.write("real.bin", "\x00\x01"+token)
	b.write("a b.json", "x\n"+token+"\n")
	b.must("git", "add", ".")
	b.silent(b.fails([]string{"BLOCKED secrets", "a b.json:2"}, "git", "commit", "-m", "x"), "real.bin")
	b.fails([]string{"a b.json:2"}, "repokit", "gate", "main")
	b.must("git", "commit", "--no-verify", "-m", "x")
	b.fails([]string{"a b.json:2", "(commit "}, "repokit", "gate", "main~1")
}

func TestPushManyTagsAndNoMergeDriver(t *testing.T) {
	b := sandbox(t)
	b.remote()
	b.must("git", "config", "merge.npm.driver", "touch "+b.home+"/driver-ran; false")
	b.commit(".gitattributes", "lock merge=npm\n", "x")
	b.commit("lock", "0\n", "x")
	b.must("git", "switch", "-c", "feat")
	b.commit("lock", "1\n", "x")
	b.must("git", "switch", "main")
	b.commit("lock", "2\n", "x")
	_, _ = b.run("git", "merge", "feat")
	b.commit("lock", "3\n", "merged")
	b.must("rm", "-f", filepath.Join(b.home, "driver-ran"))
	b.must("sh", "-c", `h=$(git rev-parse HEAD); i=0; while [ $i -lt 30000 ]; do echo "refs/tags/$i $h refs/tags/$i 0000000000000000000000000000000000000000"; i=$((i+1)); done | repokit hook pre-push origin x`)
	if _, err := os.Stat(filepath.Join(b.home, "driver-ran")); err == nil {
		t.Error("the merge driver ran")
	}
}

func TestPushFromABareRepo(t *testing.T) {
	b := sandbox(t)
	b.remote()
	bare := *b
	bare.dir = filepath.Join(b.home, "origin.git")
	b.must("git", "init", "-q", "--bare", filepath.Join(b.home, "new.git"))
	bare.must("git", "push", "--mirror", filepath.Join(b.home, "new.git"))

	b.write("k.txt", token+"\n")
	b.must("git", "add", ".")
	b.must("git", "commit", "--no-verify", "-m", "x")
	b.must("git", "push", "--no-verify", "origin", "main")
	b.must("git", "init", "-q", "--bare", filepath.Join(b.home, "newer.git"))
	bare.fails([]string{"BLOCKED secrets"}, "git", "push", "--mirror", filepath.Join(b.home, "newer.git"))
}

func TestGateSeesWhatIsNotCommitted(t *testing.T) {
	b := sandbox(t)
	b.remote()
	b.says(b.must("repokit", "gate"), "nothing differs from origin/main", "NOTHING REVIEWED")
	b.must("git", "switch", "-c", "feat")
	b.write("new.txt", token+"\n")
	b.write(".env", "A=1\n")
	before := b.must("git", "status", "--porcelain")
	b.fails([]string{"BLOCKED env-files", "BLOCKED secrets", "new.txt:1", "FAIL"}, "repokit", "gate")
	if after := b.must("git", "status", "--porcelain"); after != before {
		t.Errorf("the gate changed the index:\n%s", after)
	}
	b.commit("fine.txt", "x\n", "a commit to scan before the loose files")
	b.fails([]string{"new.txt:1"}, "repokit", "gate")
	b.must("rm", "new.txt", ".env")
	child := sandbox2(b, "repo/child")
	child.commit("a.txt", "x\n", "x")
	b.write(".repokit.yml", "only: [README.md, big.ts, fine.txt, .repokit.yml]\n")
	b.must("repokit", "gate")
	b.write("big.ts", longFile)
	b.says(b.must("repokit", "gate"), "note file-size", "big.ts  501 lines", "RULES ONLY")
}

func TestAGitOptionDoesNotHideASecret(t *testing.T) {
	b := sandbox(t)
	b.remote()
	b.write("k.txt", token+"\n")
	b.must("git", "add", ".")
	for _, set := range []string{"color.ui=always", "color.diff=always", "diff.noprefix=true", "diff.dstPrefix=x y/"} {
		b.fails([]string{"BLOCKED secrets", "k.txt:1"}, "git", "-c", set, "commit", "-m", "x")
	}
	b.must("git", "rm", "-q", "--cached", "k.txt")
	b.commit("a.txt", "a\n", "tested with "+token)
	b.fails([]string{"BLOCKED secrets", "commit message:1"}, "git", "-c", "i18n.logOutputEncoding=utf-16le", "push")
	b.must("git", "config", "i18n.logOutputEncoding", "utf-16le")
	b.fails([]string{"BLOCKED secrets", "commit message:1"}, "git", "push")
}

// The scan reads what git shows in place of a commit; the push sends the commit.
func TestAnotherCommitInItsPlace(t *testing.T) {
	b := sandbox(t)
	b.remote()
	b.commit("a.txt", "a\n", "x")
	b.write("k.txt", token+"\n")
	b.must("git", "add", ".")
	b.must("git", "commit", "--no-verify", "-m", "bad")
	bad := strings.TrimSpace(b.must("git", "rev-parse", "HEAD"))
	b.must("git", "rm", "-q", "k.txt")
	b.must("git", "commit", "-m", "y")
	b.must("git", "replace", bad, "HEAD~2")
	b.fails([]string{"BLOCKED secrets", "k.txt:1"}, "git", "push")
	b.fails([]string{"BLOCKED secrets", "k.txt:1"}, "repokit", "gate")
	b.must("git", "replace", "-d", bad)
	b.write(".git/info/grafts", strings.TrimSpace(b.must("git", "rev-parse", "HEAD"))+" "+strings.TrimSpace(b.must("git", "rev-parse", "HEAD~2"))+"\n")
	b.fails([]string{"BLOCKED secrets", "k.txt:1"}, "git", "push")
}

// guessed is a secret only because of the word next to it.
const guessed = "api_key = \"" + "q7Zk29fLx0PvT4mB" + "n8Rw1Yc6HsD3uJ5e\"\n"

// gitleaks does not read these files, because they are full of hashes: a key with a shape of its own counts there too.
func TestFilesFullOfHashes(t *testing.T) {
	b := sandbox(t)
	b.remote()
	for _, f := range []string{"x.svg", "go.sum", "yarn.lock", "Pipfile.lock", "node_modules/x/i.js", "package-lock.json"} {
		b.commit(f, guessed, "x")
		b.write(f, guessed+token+"\n")
		b.must("git", "add", "-f", f)
		b.fails([]string{"BLOCKED secrets", f + ":2  github-pat"}, "git", "commit", "-m", "x")
		b.must("git", "restore", "--staged", "--worktree", f)
	}
	b.write("ok.ts", guessed)
	b.must("git", "add", ".")
	b.fails([]string{"ok.ts:1  generic-api-key"}, "git", "commit", "-m", "x")
}

func TestSecretsInFilesThatLookBinary(t *testing.T) {
	b := sandbox(t)
	b.remote()
	b.write("backup", string(tarred(t, "plain.jsonl", []byte(token))))
	b.write("notes.dat", string(zipped(t, "plain.jsonl", []byte(token))))
	b.write("app.log", strings.Repeat("a line\n", 50)+"\x00"+token+"\n")
	b.write(".ENV", "A=1\n")
	found := []string{"BLOCKED env-files", ".ENV", "app.log:51", "notes.dat!/plain.jsonl:1", "backup!/plain.jsonl:1"}
	b.fails(found, "repokit", "gate")
	b.must("git", "add", ".")
	b.fails(found, "git", "commit", "-m", "x")
}

func TestAnIgnoredFindingIsSaid(t *testing.T) {
	b := sandbox(t)
	b.remote()
	b.must("git", "switch", "-qc", "feat")
	b.write("a.txt", token+"\n")
	b.write(".gitleaksignore", "a.txt:github-pat:1\n")
	b.must("git", "add", ".")
	const said = "adds these lines to .gitleaksignore"
	b.says(b.must("git", "commit", "-m", "x"), "note secrets  this commit "+said, "a.txt:github-pat:1")
	b.silent(b.commit("b.txt", "x", "x"), said)
}

func TestAPushSaysWhatIsIgnored(t *testing.T) {
	b := sandbox(t)
	b.remote()
	b.must("git", "switch", "-qc", "feat")
	b.commit(".gitleaksignore", "old.ts:generic-api-key:1\n", "x")
	b.says(b.must("git", "push", "-u", "origin", "feat"), "note secrets  this push adds", "old.ts:generic-api-key:1")
	b.commit("b.txt", "x", "x")
	b.silent(b.must("git", "push"), "gitleaksignore")
}

func TestAMergeSaysWhatItIgnores(t *testing.T) {
	b := sandbox(t)
	b.remote()
	b.must("git", "switch", "-qc", "side")
	b.commit(".gitleaksignore", "side.ts:generic-api-key:1\n", "x")
	b.must("git", "switch", "-qc", "feat", "main")
	b.commit("b.txt", "x", "x")
	b.must("git", "merge", "--no-commit", "--no-ff", "side")
	b.write(".gitleaksignore", "side.ts:generic-api-key:1\nown.ts:generic-api-key:2\n")
	b.must("git", "add", ".")
	out := b.must("git", "commit", "-m", "x")
	b.says(out, "note secrets  this commit adds", "own.ts:generic-api-key:2")
	b.silent(out, "side.ts")
	b.says(b.must("git", "push", "-u", "origin", "feat"), "own.ts:generic-api-key:2", "side.ts:generic-api-key:1")
}
