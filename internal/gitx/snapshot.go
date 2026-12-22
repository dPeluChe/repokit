package gitx

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Snapshot is what the working tree holds, new files included.
type Snapshot struct {
	At    time.Time
	Head  string            // empty before the first commit
	Tree  string            // the same before and after committing the same content
	Dirty map[string]string // the files that differ from Head, with the hash of each
}

// Tree is only the hash of the content. whole is false when a command can read something the
// hash does not cover: a submodule or a repo inside this one, a file git was told to skip, or
// a new one too large to read.
func Tree(root string) (tree string, whole bool, err error) {
	s, err := read(root, false)
	if err != nil {
		return "", false, err
	}
	entries, err := Files(root, "ls-files", "-v", "-s", "-z")
	if err != nil {
		return "", false, err
	}
	for _, e := range entries {
		if tag, rest, _ := strings.Cut(e, " "); tag != "H" || strings.HasPrefix(rest, "160000 ") {
			return s.Tree, false, nil
		}
	}
	fresh, err := NewFiles(root)
	return s.Tree, err == nil && !slices.ContainsFunc(fresh, func(f string) bool { return !readable(root, f) }), err
}

// Take also lists what differs from Head.
func Take(root string) (Snapshot, error) { return read(root, true) }

func read(root string, full bool) (s Snapshot, err error) {
	s.At = time.Now()
	env, done, err := WithNewFiles(root)
	if err != nil {
		return s, err
	}
	defer done()
	git := func(args ...string) (string, error) { return RunWith(root, env, "", args...) }
	// without the LFS filter, which would keep a copy of each changed file in the repo
	if _, err = git("-c", "core.fsync=none", "-c", "core.compression=0", "-c", "filter.lfs.clean=", "-c", "filter.lfs.process=", "-c", "filter.lfs.required=false", "add", "-u", "--sparse"); err != nil {
		return s, err
	}
	if s.Tree, err = git("-c", "core.fsync=none", "write-tree"); err != nil || !full {
		return s, err
	}
	base := "HEAD"
	if s.Head, err = git("rev-parse", "--verify", "--quiet", "HEAD"); err != nil {
		if base, err = emptyTree(root); err != nil {
			return s, err
		}
	}
	raw, err := git("diff-index", "--cached", "--raw", "--no-abbrev", "--no-renames", "-z", base)
	if err != nil {
		return s, err
	}
	s.Dirty = hashes(raw)
	return s, nil
}

// hashes reads `--raw -z --no-renames`: the new mode and hash of each file.
func hashes(raw string) map[string]string {
	out := map[string]string{}
	parts := strings.Split(raw, "\x00")
	for i := 0; i+1 < len(parts); i += 2 {
		if f := strings.Fields(parts[i]); len(f) == 5 {
			out[parts[i+1]] = f[1] + " " + f[3]
		}
	}
	return out
}

// Since are the files written after before, committed or not. What a pull or another branch
// brought is not in it: those commits are older or on a remote. Nor is a commit that a rebase
// wrote again with the same content.
func (s Snapshot) Since(root string, before Snapshot) ([]string, error) {
	var files []string
	for f, hash := range s.Dirty {
		if before.Dirty[f] != hash {
			files = append(files, f)
		}
	}
	if s.Head != "" && s.Head != before.Head {
		base := before.Head
		if base == "" {
			var err error
			if base, err = emptyTree(root); err != nil {
				return nil, err
			}
		}
		raw, err := Run(root, "diff-tree", "-r", "--raw", "--no-abbrev", "--no-renames", "-z", base, s.Head)
		if err != nil {
			return nil, err
		}
		now := hashes(raw)
		args := []string{"log", "--no-merges", "--name-only", "--format=", "-z", "--since=" + before.At.Format(time.RFC3339), s.Head, "--not", "--remotes"}
		if before.Head != "" {
			args = append(args, before.Head)
		}
		committed, err := Files(root, args...)
		if err != nil {
			return nil, err
		}
		for _, f := range committed {
			if now[f] != "" && now[f] != before.Dirty[f] {
				files = append(files, f)
			}
		}
	}
	slices.Sort(files)
	return slices.Compact(files), nil
}

// Top is the closest folder up from p that is a repo, without starting git.
func Top(p string) string {
	for dir := p; ; dir = filepath.Dir(dir) {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			if real, err := filepath.EvalSymlinks(dir); err == nil {
				return real
			}
			return dir
		}
		if dir == filepath.Dir(dir) {
			return ""
		}
	}
}
