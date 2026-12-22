package gitx

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTree(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		out, err := Run(dir, append([]string{"-c", "user.name=t", "-c", "user.email=t@example.org"}, args...)...)
		if err != nil {
			t.Fatal(args, err)
		}
		return out
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	take := func() Snapshot {
		t.Helper()
		s, err := Take(dir)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	git("init", "-q")
	write("a b.txt", "1\n")
	first := take()
	if first.Head != "" || len(first.Dirty) != 1 || first.Dirty["a b.txt"] == "" {
		t.Errorf("before the first commit: %+v", first)
	}
	objects := git("count-objects")
	git("add", ".")
	git("commit", "-qm", "x")
	if now := take(); now.Tree != first.Tree || now.Tree != git("rev-parse", "HEAD^{tree}") || len(now.Dirty) != 0 {
		t.Errorf("a commit of the same content: %+v, it was %s", now, first.Tree)
	}
	if objects != "0 objects, 0 kilobytes" {
		t.Errorf("it wrote in the repo: %s", objects)
	}
	write("a b.txt", "2\n")
	write("new.txt", "n\n")
	edited := take()
	if edited.Tree == first.Tree || len(edited.Dirty) != 2 || git("status", "--porcelain") != " M \"a b.txt\"\n?? new.txt" {
		t.Errorf("an edit and a new file: %+v\n%s", edited, git("status", "--porcelain"))
	}
	if err := os.Remove(filepath.Join(dir, "a b.txt")); err != nil {
		t.Fatal(err)
	}
	if gone := take(); gone.Tree == edited.Tree || gone.Dirty["a b.txt"] == "" {
		t.Errorf("a deleted file: %+v", gone)
	}
}
