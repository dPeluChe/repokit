package hooks

import (
	"slices"
	"strings"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/gitx"
)

// Pending are commands of a clone that nobody approved, and the branches whose config has them.
type Pending struct {
	ID       string
	Cfg      *config.Config
	Branches []string
}

// PendingOf reads the config of the folder, of the main branch and of every local branch with work of its own: one
// that is not checked out asks too, when somebody switches to it. bad are the ones that do not load.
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
		all[i].Branches = append(all[i].Branches, where)
	}
	cfg, err := config.Load(root, version)
	add("this folder", cfg, err)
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
