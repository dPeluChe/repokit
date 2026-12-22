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

// Take reads the working tree. The objects it needs go to a temporary folder: neither the
// index nor the object store of the repo is written.
func Take(root string) (s Snapshot, err error) {
	s = Snapshot{At: time.Now(), Dirty: map[string]string{}}
	env, done, err := WithNewFiles(root)
	if err != nil {
		return s, err
	}
	defer done()
	store, err := Path(root, "objects")
	if err != nil {
		return s, err
	}
	tmp, err := os.MkdirTemp("", "repokit-objects-")
	if err != nil {
		return s, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	env = append(env, "GIT_OBJECT_DIRECTORY="+tmp, "GIT_ALTERNATE_OBJECT_DIRECTORIES="+store)
	git := func(args ...string) (string, error) { return RunWith(root, env, "", args...) }
	// without the LFS filter, which would keep a copy of each changed file in the repo
	if _, err = git("-c", "core.fsync=none", "-c", "core.compression=0", "-c", "filter.lfs.clean=", "-c", "filter.lfs.process=", "-c", "filter.lfs.required=false", "add", "-u", "--sparse"); err != nil {
		return s, err
	}
	if s.Tree, err = git("-c", "core.fsync=none", "write-tree"); err != nil {
		return s, err
	}
	base := "HEAD"
	if s.Head, err = git("rev-parse", "--verify", "--quiet", "HEAD"); err != nil {
		if base, err = git("hash-object", "-t", "tree", os.DevNull); err != nil {
			return s, err
		}
	}
	raw, err := git("diff-index", "--cached", "--raw", "--no-abbrev", "--no-renames", "-z", base)
	if err != nil {
		return s, err
	}
	parts := strings.Split(raw, "\x00")
	for i := 0; i+1 < len(parts); i += 2 {
		if f := strings.Fields(parts[i]); len(f) == 5 {
			s.Dirty[parts[i+1]] = f[1] + " " + f[3]
		}
	}
	return s, nil
}

// Since are the files written after before, committed or not. What a pull or another branch
// brought is not in it: those commits are older or on a remote.
func (s Snapshot) Since(root string, before Snapshot) ([]string, error) {
	var files []string
	for f, hash := range s.Dirty {
		if before.Dirty[f] != hash {
			files = append(files, f)
		}
	}
	if s.Head != "" && s.Head != before.Head {
		args := []string{"log", "--no-merges", "--name-only", "--format=", "-z", "--since=" + before.At.Format(time.RFC3339), s.Head, "--not", "--remotes"}
		if before.Head != "" {
			args = append(args, before.Head)
		}
		committed, err := Files(root, args...)
		if err != nil {
			return nil, err
		}
		files = append(files, committed...)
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
