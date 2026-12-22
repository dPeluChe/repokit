package rules

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/gitx"
)

const maxNewFile = 1 << 20

var diffArgs = []string{"diff", "-U0", "--no-ext-diff"}

// StagedDiff is what the next commit changes.
func StagedDiff(root string) (string, error) {
	return gitx.Run(root, append(diffArgs, "--cached")...)
}

// BranchDiff is everything since base, files not added to git yet included. The repo's
// own index is never written.
func BranchDiff(root, base string) (string, error) {
	tmp, err := os.MkdirTemp("", "repokit-index-")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	index := filepath.Join(tmp, "index")
	if err := copyIndex(root, index); err != nil {
		return "", err
	}
	env := []string{"GIT_INDEX_FILE=" + index}
	files, err := gitx.Files(root, "ls-files", "-o", "-z", "--exclude-standard")
	if err != nil {
		return "", err
	}
	var fresh []string
	for _, f := range files {
		if info, err := os.Lstat(filepath.Join(root, f)); err == nil && !info.IsDir() && info.Size() <= maxNewFile {
			fresh = append(fresh, f)
		}
	}
	if len(fresh) > 0 {
		if _, err := gitx.RunWith(root, env, strings.Join(fresh, "\x00"), "--literal-pathspecs", "add", "-N",
			"--pathspec-from-file=-", "--pathspec-file-nul"); err != nil {
			return "", err
		}
	}
	return gitx.RunWith(root, env, "", append(diffArgs, base)...)
}

func copyIndex(root, to string) error {
	from, err := gitx.Path(root, "index")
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

// ConfigWeakened compares the repo's own rules: a change may add checks, but dropping or
// editing one needs a person to agree.
func ConfigWeakened(before, after *config.Config) (out []Lowered) {
	add := func(text string) { out = append(out, Lowered{"config", config.File, text, 0}) }
	if before == nil {
		return nil
	}
	if after == nil {
		add("the file is gone")
		return out
	}
	for _, c := range before.Checks {
		switch now, ok := after.Find(c.Name); {
		case !ok:
			add("check " + c.Name + " removed")
		case now != c:
			add("check " + c.Name + " changed, it was: " + c.Cmd)
		}
	}
	for _, list := range []struct {
		name          string
		before, after []string
	}{{"commit", before.Commit, after.Commit}, {"push", before.Push, after.Push}} {
		for _, n := range missing(list.before, list.after) {
			add(n + " no longer runs on " + list.name)
		}
	}
	for _, r := range missing(after.Off, before.Off) {
		add("rule " + r + " turned off")
	}
	return out // a raised limit is already a threshold finding
}

func missing(from, in []string) (out []string) {
	has := map[string]bool{}
	for _, s := range in {
		has[s] = true
	}
	for _, s := range from {
		if !has[s] {
			out = append(out, s)
		}
	}
	return out
}
