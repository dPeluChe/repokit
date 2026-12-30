package tree

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dPeluChe/repokit/internal/gitx"
)

// other is a repo near this one that its docs may talk about.
type other struct {
	dir              string
	asked            bool
	scripts, targets []string
}

// elsewhere asks the repos cloned inside this one and the workspace it is cloned in. The ones cloned
// beside it do not count: two projects with a src/index.ts say nothing about each other.
func (t *Tree) elsewhere(is func(*other) bool) bool {
	if !t.looked {
		t.looked = true
		for _, dir := range around(t.root) {
			t.others = append(t.others, &other{dir: dir})
		}
	}
	return slices.ContainsFunc(t.others, is)
}

func around(root string) []string {
	common, err := gitx.CommonDir(root)
	if err != nil {
		return nil
	}
	clone := filepath.Dir(common) // a worktree can be anywhere: its clone is in the workspace
	out := slices.DeleteFunc(gitx.Below(clone, 2), func(d string) bool {
		link, _ := os.ReadFile(filepath.Join(d, ".git")) // a folder, except in a worktree or a submodule
		return d == clone || strings.Contains(string(link), "/worktrees/")
	})
	home, _ := os.UserHomeDir()
	for d := filepath.Dir(clone); d != home && d != filepath.Dir(d); d = filepath.Dir(d) {
		if _, err := os.Lstat(filepath.Join(d, ".git")); err == nil {
			return append(out, d)
		}
	}
	return out
}

func (o *other) has(p string) bool {
	_, err := os.Lstat(filepath.Join(o.dir, path.Clean(p)))
	return err == nil
}

func (o *other) runs(run []string) bool {
	if !o.asked {
		o.asked = true
		read := func(name string) string {
			b, _ := os.ReadFile(filepath.Join(o.dir, name))
			return string(b)
		}
		o.scripts, o.targets = scriptsOf(read("package.json")), targetsOf(read("Makefile"))
	}
	names := o.scripts
	if run[2] != "" {
		names = o.targets
	}
	return slices.Contains(names, run[3])
}
