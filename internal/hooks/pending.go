package hooks

import (
	"errors"
	"slices"
	"strings"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/gitx"
)

// Pending are commands of a clone that nobody approved, and the folders and branches whose config has them.
type Pending struct {
	ID    string
	Cfg   *config.Config
	Where []string
}

// PendingOf reads the config of the clone and its worktrees as they are on the disk, which is what a hook reads, and
// then of the main branch and of every local branch that is not merged: those ask when somebody switches to them. A
// merged branch that nobody has open is left out, since it only has an older config. bad are the ones that do not load.
func PendingOf(root, version string) (all []Pending, bad []string, err error) {
	add := func(where string, cfg *config.Config, err error) {
		if err != nil {
			bad = append(bad, where)
			return
		}
		if cfg == nil || len(cfg.Quick()) == 0 || Trusted(root, cfg) {
			return
		}
		id := commands(cfg)
		i := slices.IndexFunc(all, func(p Pending) bool { return p.ID == id })
		if i < 0 {
			i, all = len(all), append(all, Pending{ID: id, Cfg: cfg})
		}
		all[i].Where = append(all[i].Where, where)
	}
	trees, err := gitx.Worktrees(root)
	mine, err2 := gitx.CommonDir(root)
	if err = errors.Join(err, err2); err != nil {
		return nil, nil, err
	}
	for _, folder := range trees {
		if common, err := gitx.CommonDir(folder); err != nil || common != mine {
			continue
		}
		where := "worktree " + folder
		switch {
		case folder == root:
			where = "this folder"
		case folder == gitx.MainClone(root):
			where = "its clone " + folder
		}
		cfg, err := config.Load(folder, version)
		add(where, cfg, err)
	}
	var refs []string
	base := gitx.DefaultBranch(root)
	args := []string{"for-each-ref", "--sort=-committerdate", "--format=%(refname:lstrip=2)", "refs/heads"}
	if base != "" {
		refs, args = append(refs, base), append(args, "--no-merged="+base)
	}
	out, _ := gitx.Run(root, args...)
	refs = append(refs, strings.Fields(out)...)
	specs := make([]string, len(refs))
	for i, ref := range refs {
		specs[i] = ref + ":" + config.File
	}
	texts, err := gitx.Blobs(root, specs)
	if err != nil {
		return nil, nil, err
	}
	for i, ref := range refs {
		if text, ok := texts[specs[i]]; ok {
			cfg, err := config.Parse([]byte(text), version)
			add(ref, cfg, err)
		}
	}
	return all, bad, nil
}
