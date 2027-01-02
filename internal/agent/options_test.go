package agent

import "testing"

func TestOptionsCutShort(t *testing.T) {
	here := Place{Home: t.TempDir(), Work: []string{"/x/repo"}}
	for cut, whole := range map[string]string{
		"git push origin --del x":                         "git push origin --delete x",
		"git push --mir":                                  "git push --mirror",
		"git reset --har HEAD~1":                          "git reset --hard HEAD~1",
		"git clean --for -d":                              "git clean --force -d",
		"git checkout --forc":                             "git checkout --force",
		"git switch --disc x":                             "git switch --discard-changes x",
		"git worktree remove --forc x":                    "git worktree remove --force x",
		"git update-ref --del refs/heads/x":               "git update-ref --delete refs/heads/x",
		"git commit --no-veri -m x":                       "git commit --no-verify -m x",
		"git config --unset-a core.hooksPath":             "git config --unset-all core.hooksPath",
		"git config --glob --unset-a core.hooksPath":      "git config --global --unset-all core.hooksPath",
		"git config --fil x core.hooksPath /tmp/h":        "git config --file x core.hooksPath /tmp/h",
		"git config --typ path core.hooksPath /tmp/h":     "git config --type path core.hooksPath /tmp/h",
		"git config set --comm why core.hooksPath /tmp/h": "git config set --comment why core.hooksPath /tmp/h",
		"env --un HOME git push":                          "env --unset HOME git push",
		"env --un=HOME git push":                          "env --unset=HOME git push",
		"env -vu HOME git push":                           "env -u HOME git push",
		"env -vuHOME git push":                            "env -uHOME git push",
		"env --uns A --chd /x git push -f":                "env --unset A --chdir /x git push -f",
		"env -S 'git push -f'":                            "git push -f",
		`env -S 'git push\_-f'`:                           "git push -f",
		`env -S 'git push -f\c x'`:                        "git push -f",
		`env -S 'git push "-f"'`:                          "git push -f",
		`env -S 'sh -c "true\ngit push -f"'`:              "git push -f",
		`env -S 'sh -c git\tpush\t-f'`:                    "git push -f",
		`env -S "sh -c 'git push -f'"`:                    "git push -f",
		`SUDO= env -S '${SUDO} git push -f'`:              "git push -f",
		`X='git push -f' env -S 'sh -c ${X}'`:             "git push -f",
		`env -S '${SUDO}${X} git push -f'`:                "git push -f",
		`env -S 'rm -rf ${HOME}'`:                         "rm -rf ~",
		`env -S 'rm -rf "${HOME}"'`:                       "rm -rf ~",
		"gnohup git push -f":                              "git push -f",
		"env --spl='git push' -f":                         "git push -f",
		"env -iS'git push'":                               "env -i git push",
		"env -S '-u HOME git' push":                       "env -u HOME git push",
		"env -P /bin git push -f":                         "git push -f",
		"genv -u HOME git push":                           "env -u HOME git push",
		"gxargs -n 1 git push -f":                         "xargs -n 1 git push -f",
		"timeout --sig KILL 5 git push -f":                "timeout --signal KILL 5 git push -f",
		"timeout --fore 5 git push -f":                    "timeout --foreground 5 git push -f",
		"xargs --max-a 1 git push -f":                     "xargs --max-args 1 git push -f",
		"git config --remove-sec hook.x":                  "git config --remove-section hook.x",
		"rm --rec ~":                                      "rm --recursive ~",
		"rm --recurs --for ~":                             "rm --recursive --force ~",
		"env --ignore-env git push":                       "env --ignore-environment git push",
		"ln --sym ~ z && rm -r z/":                        "ln --symbolic ~ z && rm -r z/",
		"git branch --delete --for x":                     "git branch --delete --force x",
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
		"env --un A git push", "env -vu A git push", "env --uns=HOMES git push", "env -S 'A=1 git' push", "env -C /x/info git push", "git config --fil core.hooksPath user.name",
	} {
		if blocked, asked, _ := command(c, "/x/repo", here); blocked.What != "" || len(asked) > 0 {
			t.Errorf("%s: %v %v", c, blocked, asked)
		}
	}
}
