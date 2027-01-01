package tree

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dPeluChe/repokit/internal/gitx"
)

// Elsewhere is true when a repo near this one has the path or the command that b names: the ones cloned
// inside it and the workspace it is cloned in. The ones cloned beside it do not count: two projects with a
// src/index.ts say nothing about each other.
func (t *Tree) Elsewhere(b Broken) bool {
	if b.Problem == otherCase {
		return false // it is a file of this repo
	}
	if !t.looked {
		t.looked, t.others = true, around(t.root)
	}
	return slices.ContainsFunc(t.others, func(dir string) bool {
		if b.Kind == Command {
			return hasCommand(dir, runs.FindStringSubmatch(b.Target))
		}
		_, err := os.Lstat(filepath.Join(dir, path.Clean(b.Target)))
		return err == nil
	})
}

// beside is true for a path into a repo of this workspace that is cloned next to its root and not inside.
// The root keeps its repos out of git: without that, the same link is just broken.
func (t *Tree) beside(p string) bool {
	name, _, _ := strings.Cut(p, "/")
	up, own := filepath.Split(gitx.MainClone(t.root))
	if t.dirs[name] || name == "" || name == own {
		return false // it is about this repo
	}
	if _, err := os.Stat(filepath.Join(up, name, ".git")); err != nil {
		return false
	}
	if _, err := os.Lstat(filepath.Join(up, p)); err != nil {
		return false
	}
	_, err := gitx.Run(t.root, "check-ignore", "-q", "--no-index", "--", name+"/")
	return err == nil
}

func around(root string) []string {
	clone := gitx.MainClone(root) // a worktree can be anywhere: its clone is in the workspace
	out := slices.DeleteFunc(gitx.Below(clone, 2), func(d string) bool {
		link, _ := os.ReadFile(filepath.Join(d, ".git")) // a folder, except in a worktree or a submodule
		return d == clone || strings.Contains(string(link), "/worktrees/")
	})
	home, _ := os.UserHomeDir()
	if real, err := filepath.EvalSymlinks(home); err == nil {
		home = real
	}
	if up := gitx.Top(filepath.Dir(clone)); up != "" && !strings.HasPrefix(home+"/", up+"/") {
		out = append(out, up) // a home that is a repo is no workspace
	}
	return out
}

func hasCommand(dir string, run []string) bool {
	read := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(dir, name))
		return string(b)
	}
	if run[2] != "" {
		return slices.Contains(targetsOf(read("Makefile")), run[3])
	}
	return slices.Contains(scriptsOf(read("package.json")), run[3])
}
