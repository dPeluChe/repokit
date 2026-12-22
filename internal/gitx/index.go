package gitx

import (
	"os"
	"path/filepath"
	"strings"
)

const maxNewFile = 1 << 20

// WithNewFiles gives the environment for git commands that also see the files not added
// yet. It works on a copy: the repo's own index is never written.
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
	index := filepath.Join(tmp, "index")
	if err := copyIndex(root, index); err != nil {
		return nil, nil, err
	}
	env = []string{"GIT_INDEX_FILE=" + index}
	files, err := NewFiles(root)
	if err != nil {
		return nil, nil, err
	}
	var fresh []string
	for _, f := range files {
		if info, err := os.Lstat(filepath.Join(root, f)); err == nil && !info.IsDir() && info.Size() <= maxNewFile {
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

// NewFiles are the ones git does not track and does not ignore.
func NewFiles(root string) ([]string, error) {
	return Files(root, "ls-files", "-o", "-z", "--exclude-standard")
}

func copyIndex(root, to string) error {
	from, err := Path(root, "index")
	if err != nil {
		return err
	}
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
