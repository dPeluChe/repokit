package rules

import (
	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/gitx"
)

var diffArgs = []string{"diff", "-U0", "--no-ext-diff"}

// StagedDiff is what the next commit changes.
func StagedDiff(root string) (string, error) {
	return gitx.Run(root, append(diffArgs, "--cached")...)
}

// BranchDiff is everything since base; env is the one of gitx.WithNewFiles.
func BranchDiff(root, base string, env []string) (string, error) {
	return gitx.RunWith(root, env, "", append(diffArgs, base)...)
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
