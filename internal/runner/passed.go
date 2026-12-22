package runner

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/gitx"
)

const passedFile = "repokit/passed.json"

// A pass is about one content of the working tree. It does not see what git ignores, such as
// node_modules, so it is only good for a while.
const passLasts = 12 * time.Hour

type pass struct {
	Tree string
	At   time.Time
	Own  bool // repokit saw the exit code, and Tree covers everything the check could read
}

func passes(root string) map[string]pass {
	all := map[string]pass{}
	if p, err := gitx.Path(root, passedFile); err == nil {
		b, _ := os.ReadFile(p)
		_ = json.Unmarshal(b, &all) // an unreadable file only means running again
	}
	return all
}

func key(c config.Check) string { return c.Name + ": " + c.Cmd }

func remember(root, tree string, own bool, checks []config.Check) {
	all := passes(root)
	for _, c := range checks {
		if old := all[key(c)]; own || !old.Own || old.Tree != tree {
			all[key(c)] = pass{tree, time.Now(), own}
		}
	}
	if b, err := json.Marshal(all); err == nil {
		_, _ = gitx.Save(root, passedFile, b)
	}
}

// Saw keeps that somebody else ran the check, whose exit code may be hidden by a pipe: good to
// stop asking for it, not to skip it on push.
func Saw(root, tree string, checks []config.Check) { remember(root, tree, false, checks) }

// Pending leaves out the checks that passed on this tree. own trusts only repokit's runs.
func Pending(root, tree string, checks []config.Check, own bool) (left, passed []config.Check) {
	all := passes(root)
	for _, c := range checks {
		p, ok := all[key(c)]
		if ok && p.Tree == tree && time.Since(p.At) < passLasts && (p.Own || !own) {
			passed = append(passed, c)
		} else {
			left = append(left, c)
		}
	}
	return left, passed
}

var packageRunner = regexp.MustCompile(`\b(npm|pnpm|yarn|bun)( run)?( -s| --silent)? `)

// A command that takes the text of another one and does not run it.
var mentions = regexp.MustCompile(`^\s*(echo|printf|git|gh|grep|rg|cat|#)\b`)

// Ran says whether a shell command includes the check: `pnpm lint` is `npm run lint`.
func Ran(command string, c config.Check) bool {
	plain := func(s string) string {
		s = strings.ReplaceAll(strings.TrimSpace(s), "\n", " ; ")
		return packageRunner.ReplaceAllString(strings.Join(strings.Fields(s), " "), "pm ")
	}
	before, rest, ok := strings.Cut(plain(command), plain(c.Cmd))
	if !ok || rest != "" && !strings.ContainsAny(rest[:1], " ;&|)\"'") {
		return false
	}
	return !mentions.MatchString(before[strings.LastIndexAny(before, ";&|(")+1:])
}
