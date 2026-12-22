package runner

import (
	"encoding/json"
	"fmt"
	"io"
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
	Own  bool // repokit ran it and saw the exit code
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

// RunNew is Run for a hook: what already passed on this same code does not run again.
func RunNew(w io.Writer, root string, checks []config.Check) bool {
	if len(checks) == 0 {
		return true
	}
	if len(passes(root)) > 0 {
		if now, err := gitx.Take(root); err == nil {
			var passed []config.Check
			if checks, passed = Pending(root, now.Tree, checks, true); len(passed) > 0 {
				fmt.Fprintf(w, "repokit ok: %s already passed on this same code\n", strings.Join(config.Names(passed), ", "))
			}
		}
	}
	return Run(w, root, checks, false)
}

var packageRunner = regexp.MustCompile(`\b(npm|pnpm|yarn|bun)( run)?( -s| --silent)? `)

// Ran says whether a shell command includes the check: `pnpm lint` is `npm run lint`.
func Ran(command string, c config.Check) bool {
	plain := func(s string) string {
		return packageRunner.ReplaceAllString(strings.Join(strings.Fields(s), " "), "pm ")
	}
	cmd := plain(c.Cmd)
	i := strings.Index(plain(command), cmd)
	if i < 0 {
		return false
	}
	rest := plain(command)[i+len(cmd):]
	return rest == "" || strings.ContainsAny(rest[:1], " ;&|)\"'")
}
