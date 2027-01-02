package agent

import "testing"

func TestOptionsCutShort(t *testing.T) {
	here := Place{Home: t.TempDir(), Work: []string{"/x/repo"}}
	for cut, whole := range map[string]string{
		"git push origin --del x":                "git push origin --delete x",
		"git push --mir":                         "git push --mirror",
		"git reset --har HEAD~1":                 "git reset --hard HEAD~1",
		"git clean --for -d":                     "git clean --force -d",
		"git checkout --forc":                    "git checkout --force",
		"git switch --disc x":                    "git switch --discard-changes x",
		"git worktree remove --forc x":           "git worktree remove --force x",
		"git update-ref --del refs/heads/x":      "git update-ref --delete refs/heads/x",
		"git commit --no-veri -m x":              "git commit --no-verify -m x",
		"git config --uns core.hooksPath":        "git config --unset core.hooksPath",
		"git config --glob --uns core.hooksPath": "git config --global --unset core.hooksPath",
		"git config --remove-sec hook.x":         "git config --remove-section hook.x",
		"rm --rec ~":                             "rm --recursive ~",
		"rm --recurs --for ~":                    "rm --recursive --force ~",
		"env --ignore-env git push":              "env --ignore-environment git push",
		"ln --sym ~ z && rm -r z/":               "ln --symbolic ~ z && rm -r z/",
		"git branch --del --for x":               "git branch --delete --force x",
	} {
		said := func(c string) string {
			blocked, asked, _ := command(c, "/x/repo", here)
			if len(asked) > 0 {
				return asked[0].What
			}
			return blocked.What
		}
		if got, want := said(cut), said(whole); got == "" || got != want {
			t.Errorf("%s: %q, and whole %q", cut, got, want)
		}
	}
	for _, c := range []string{
		"git push --force-with-lease", "git push --forc", "git push --no-thin", "git reset --soft HEAD~1", "git clean --dry -f", "git config --get core.hooksPath",
		"git branch --format x", "git commit --no-edit", "rm --force x", "rm --recursive dist", "git restore --stag .", "git push --dry-run",
	} {
		if blocked, asked, _ := command(c, "/x/repo", here); blocked.What != "" || len(asked) > 0 {
			t.Errorf("%s: %v %v", c, blocked, asked)
		}
	}
}
