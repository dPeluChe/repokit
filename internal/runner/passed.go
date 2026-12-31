package runner

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/gitx"
)

const passedFile = "repokit/passed.json"

// passes is the tree each check last passed on. It is for reminders only: the tree does not
// see what git ignores, converts or filters, so no hook may skip a check because of it.
func passes(root string) map[string]string {
	all := map[string]string{}
	if p, err := gitx.Path(root, passedFile); err == nil {
		b, _ := os.ReadFile(p)
		_ = json.Unmarshal(b, &all) // an unreadable file only means one more reminder
	}
	return all
}

func key(c config.Check) string { return c.Name + ": " + c.Cmd }

// Passed keeps that these checks ran fine on this tree.
func Passed(root, tree string, checks []config.Check) {
	all := passes(root)
	for _, c := range checks {
		all[key(c)] = tree
	}
	if b, err := json.Marshal(all); err == nil {
		_, _ = gitx.Save(root, passedFile, b)
	}
}

// Pending are the checks that have not passed on this tree.
func Pending(root, tree string, checks []config.Check) (left []config.Check) {
	all := passes(root)
	for _, c := range checks {
		if all[key(c)] != tree {
			left = append(left, c)
		}
	}
	return left
}

var packageRunner = regexp.MustCompile(`\b(npm|pnpm|yarn|bun)( run)?( -s| --silent)? `)

// A command that takes the text of another one and does not run it.
var mentions = regexp.MustCompile(`^\s*(echo|printf|git|gh|grep|rg|cat|#)\b`)

// Quoted text is only text, unless a shell gets it to run.
var shellArg = regexp.MustCompile(`\b(sh|bash|zsh) -\w*c ['"]$`)

// What comes after hides how it ended: `npm test || true`.
var hidden = regexp.MustCompile(`^(?:[^;&]|>&|&>)*\|\|`)

// Ran says whether a shell command includes the check: `pnpm lint` is `npm run lint`.
func Ran(command string, c config.Check) bool {
	plain := func(s string) string {
		s = strings.ReplaceAll(strings.TrimSpace(s), "\n", " ; ")
		return packageRunner.ReplaceAllString(strings.Join(strings.Fields(s), " "), "pm ")
	}
	before, rest, ok := strings.Cut(plain(command), plain(c.Cmd))
	if !ok || rest != "" && !strings.ContainsAny(rest[:1], " ;&|)\"'") || hidden.MatchString(rest) {
		return false
	}
	if strings.HasSuffix(before, "'") || strings.HasSuffix(before, `"`) {
		return shellArg.MatchString(before)
	}
	return !mentions.MatchString(before[strings.LastIndexAny(before, ";&|(")+1:])
}
