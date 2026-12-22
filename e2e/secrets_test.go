package e2e

import (
	"os"
	"path/filepath"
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
	b.must("git", "add", ".")
	b.fails([]string{"BLOCKED secrets", "shared.txt:2"}, "git", "commit", "-m", "x")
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
	b.says(b.must("repokit", "gate"), "nothing differs from origin/main", "PASS")
	b.must("git", "switch", "-c", "feat")
	b.write("new.txt", token+"\n")
	b.write(".env", "A=1\n")
	before := b.must("git", "status", "--porcelain")
	b.fails([]string{"BLOCKED env-files", "BLOCKED secrets", "new.txt:1", "FAIL"}, "repokit", "gate")
	if after := b.must("git", "status", "--porcelain"); after != before {
		t.Errorf("the gate changed the index:\n%s", after)
	}
	b.must("rm", "new.txt", ".env")
	b.write("big.ts", longFile)
	b.says(b.must("repokit", "gate"), "note file-size", "big.ts  501 lines", "PASS")
}
