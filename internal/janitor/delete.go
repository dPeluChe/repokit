package janitor

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/dPeluChe/repokit/internal/gitx"
)

// Delete removes the branches that are Done and in no worktree. How to bring each one back is
// written before the first one goes.
func Delete(root string, items []Item) (deleted int, undo string, failed []string, err error) {
	var gone []Item
	var lines strings.Builder
	fmt.Fprintf(&lines, "# %s\n", time.Now().Format(time.DateTime))
	for _, i := range items {
		if i.Fate == Done && i.Folder == "" {
			gone = append(gone, i)
			fmt.Fprintf(&lines, "git branch %s %s  # %s\n", gitx.Quote(i.Branch), i.SHA, i.Why)
		}
	}
	if len(gone) == 0 {
		return 0, "", nil, nil
	}
	common, err := gitx.CommonDir(root)
	if err != nil {
		return 0, "", nil, err
	}
	undo = filepath.Join(common, "repokit", "deleted-branches.txt")
	if err := add(undo, lines.String()); err != nil {
		return 0, "", nil, err
	}
	for _, i := range gone {
		now, err := gitx.Run(root, "rev-parse", "refs/heads/"+i.Branch)
		if err == nil && now != i.SHA {
			err = errors.New("it has a new commit")
		}
		if err == nil {
			_, err = gitx.Run(root, "branch", "-D", "--", i.Branch)
		}
		if err != nil {
			failed = append(failed, i.Branch+"  "+err.Error())
			continue
		}
		deleted++
	}
	return deleted, undo, failed, nil
}

func add(file, text string) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(text); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
