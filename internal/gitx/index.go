package gitx

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// MaxNewFile is the size of the biggest file not added yet that a diff shows.
const MaxNewFile = 1 << 20

// WithNewFiles gives the environment for git commands that also see the files not added
// yet. It works on a copy of the index and a folder of its own for new objects: neither
// the index nor the object store of the repo is written.
func WithNewFiles(root string) (env []string, done func(), err error) {
	tmp, err := os.MkdirTemp("", "repokit-index-")
	if err != nil {
		return nil, nil, err
	}
	done = func() { _ = os.RemoveAll(tmp) }
	defer func() {
		if err != nil {
			done()
		}
	}()
	out, err := Run(root, "rev-parse", "--path-format=absolute", "--git-path", "index", "--git-path", "objects")
	if err != nil {
		return nil, nil, err
	}
	from, store, _ := strings.Cut(out, "\n")
	index, objects := filepath.Join(tmp, "index"), filepath.Join(tmp, "objects")
	if err := errors.Join(os.Mkdir(objects, 0o700), copyIndex(from, index)); err != nil {
		return nil, nil, err
	}
	env = []string{"GIT_INDEX_FILE=" + index, "GIT_OBJECT_DIRECTORY=" + objects, "GIT_ALTERNATE_OBJECT_DIRECTORIES=" + store}
	files, err := NewFiles(root)
	if err != nil {
		return nil, nil, err
	}
	var fresh []string
	for _, f := range files {
		if info, err := os.Lstat(filepath.Join(root, f)); err == nil && !info.IsDir() && info.Size() <= MaxNewFile {
			fresh = append(fresh, f)
		}
	}
	if len(fresh) > 0 {
		if _, err := RunWith(root, env, strings.Join(fresh, "\x00"), "--literal-pathspecs", "add", "-N", "--sparse",
			"--pathspec-from-file=-", "--pathspec-file-nul"); err != nil {
			return nil, nil, err
		}
	}
	return env, done, nil
}

// AllFiles are the ones git tracks and the ones it would.
func AllFiles(root string) ([]string, error) {
	return Files(root, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
}

// Here are the files of a list that were not deleted. One that a sparse checkout leaves out was not.
func Here(root string, files []string) ([]string, error) {
	all, err := AllFiles(root)
	if err != nil {
		return nil, err
	}
	gone, err := Files(root, "ls-files", "-z", "--deleted")
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(common(files, all), func(f string) bool { return slices.Contains(gone, f) }), nil
}

// At are the files of a list that a commit has.
func At(root, commit string, files []string) ([]string, error) {
	had, err := Files(root, "ls-tree", "-r", "-z", "--name-only", "--full-tree", commit)
	if err != nil {
		return nil, err
	}
	return common(files, had), nil
}

func common(files, in []string) []string {
	slices.Sort(in)
	return slices.DeleteFunc(slices.Clone(files), func(f string) bool {
		_, ok := slices.BinarySearch(in, f)
		return !ok
	})
}

// NewFiles are the ones git does not track and does not ignore.
func NewFiles(root string) ([]string, error) {
	return Files(root, "ls-files", "-o", "-z", "--exclude-standard")
}

func copyIndex(from, to string) error {
	b, err := os.ReadFile(from)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := os.WriteFile(to, b, 0o600); err != nil {
		return err
	}
	// a fresh mtime would hide an edit made in the same second from git
	info, err := os.Stat(from)
	if err != nil {
		return err
	}
	return os.Chtimes(to, info.ModTime(), info.ModTime())
}
