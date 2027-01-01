package feedback

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dPeluChe/repokit/internal/gitx"
)

func TestLongLines(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil {
		t.Fatalf("%s", out)
	}
	Remember(root, "repokit run", strings.Repeat("é", 2<<20)+"\nsecond line")
	block := LastBlock(root)
	if !strings.Contains(block, "second line") || len(block) > 3*maxLine {
		t.Errorf("a block of %d bytes", len(block))
	}

	file, err := File()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	// an older version wrote the first one; the second is broken and the last has no new line yet
	text := `{"text":"one","block":"` + strings.Repeat("x", 2<<20) + `"}` + "\n{broken\n" + `{"text":"three"}`
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	all, err := All()
	if err != nil || len(all) != 3 {
		t.Fatalf("%d threads, %v", len(all), err)
	}
	if all[0].Text != "one" || !strings.Contains(all[1].Text, "line 2") || all[2].Text != "three" {
		t.Errorf("%q %q %q", all[0].Text, all[1].Text, all[2].Text)
	}
	if p, err := gitx.Path(root, lastFile); err != nil || !strings.Contains(p, ".git") {
		t.Errorf("the block goes in the git folder, not in %q (%v)", p, err)
	}
}
