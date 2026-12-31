package janitor

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/dPeluChe/repokit/internal/gitx"
)

// Delete removes these branches. How to bring each one back is written before the first one goes.
func Delete(root string, items []Item) (undo string, failed []string, err error) {
	var lines strings.Builder
	fmt.Fprintf(&lines, "# %s. After a while git throws the commits away; then: git fetch origin pull/<PR>/head:<branch>\n", time.Now().Format(time.DateTime))
	for _, i := range items {
		fmt.Fprintf(&lines, "git branch %s %s  # %s\n", gitx.Quote(i.Branch), i.SHA, i.Why)
	}
	common, err := gitx.CommonDir(root)
	if err != nil {
		return "", nil, err
	}
	undo = filepath.Join(common, "repokit", "deleted-branches.txt")
	if err := add(undo, lines.String()); err != nil {
		return "", nil, err
	}
	now, err := branches(root)
	if err != nil {
		return "", nil, err
	}
	args := []string{"branch", "-D", "--"}
	for _, i := range items {
		if now[i.Branch] == i.SHA {
			args = append(args, i.Branch)
		} else if now[i.Branch] != "" {
			failed = append(failed, i.Branch+"  it has a new commit")
		}
	}
	if len(args) == 3 {
		return undo, failed, nil
	}
	if _, err := gitx.Run(root, args...); err == nil {
		return undo, failed, nil
	}
	// one that git cannot write stops all of them: go one by one
	left, err := branches(root)
	if err != nil {
		return "", nil, err
	}
	for _, b := range args[3:] {
		if left[b] == "" {
			continue
		}
		if _, err := gitx.Run(root, "branch", "-D", "--", b); err != nil {
			why, _, _ := strings.Cut(err.Error(), "\n")
			failed = append(failed, b+"  "+strings.TrimPrefix(why, "error: "))
		}
	}
	return undo, failed, nil
}

func branches(root string) (map[string]string, error) {
	out, err := gitx.Run(root, "for-each-ref", "--format=%(refname:lstrip=2) %(objectname)", "refs/heads")
	at := map[string]string{}
	for l := range strings.SplitSeq(out, "\n") {
		name, sha, _ := strings.Cut(l, " ")
		at[name] = sha
	}
	return at, err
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
