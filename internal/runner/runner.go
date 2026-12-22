// Package runner runs a project's own checks and reports them in one format.
package runner

import (
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/detect"
	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/report"
)

var unsafeName = regexp.MustCompile(`[^\w.-]+`)

// Mode is what to do with the checks that pass, or already did.
type Mode int

const (
	All      Mode = iota // run all of them; one line when everything is fine
	Evidence             // the same with a line per check
	OnlyNew              // leave out what already passed on this same code
)

// Run executes the checks in order and reports whether all passed. Of a check that fails, only
// the problems are printed.
func Run(w io.Writer, root string, checks []config.Check, mode Mode) bool {
	if len(checks) == 0 {
		return true
	}
	before, whole, snapErr := gitx.Tree(root)
	if mode == OnlyNew && snapErr == nil && whole {
		left, done := Pending(root, before, checks, true)
		if len(done) > 0 {
			fmt.Fprintf(w, "repokit ok: %s already passed on this same code\n", strings.Join(config.Names(done), ", "))
		}
		if len(left) == 0 {
			return true
		}
		checks = left
	}
	env := append(gitx.CleanEnv(root), "NO_COLOR=1")
	start := time.Now()
	var passed []config.Check
	ok, hinted := true, false
	for _, c := range checks {
		t := time.Now()
		cmd := exec.Command("sh", "-c", c.Cmd)
		cmd.Dir, cmd.Env = root, env
		out, err := cmd.CombinedOutput()
		if err == nil {
			passed = append(passed, c)
			if mode == Evidence {
				fmt.Fprintf(w, "ok   %s  %s  (%s)\n", c.Name, seconds(t), c.Cmd)
			}
			continue
		}
		ok = false
		fmt.Fprint(w, report.Failure(c.Name, c.Cmd, seconds(t), root, string(out), "repokit run "+c.Name, save(root, c.Name, out)))
		if !hinted && missingDeps(root, cmd.ProcessState.ExitCode(), string(out)) {
			hinted = true
			fmt.Fprintf(w, "Dependencies are not installed here: run `%s` first\n", detect.InstallCmd(root))
		}
	}
	if ok && mode != Evidence {
		fmt.Fprintf(w, "repokit ok: %s in %s\n", strings.Join(config.Names(passed), ", "), seconds(start))
	}
	// a check that rewrites files, or an edit in the meantime: nobody knows what it passed on
	if len(passed) > 0 && snapErr == nil {
		if after, still, err := gitx.Tree(root); err == nil && before == after {
			remember(root, after, whole && still, passed)
		}
	}
	return ok
}

func seconds(t time.Time) string { return fmt.Sprintf("%.0fs", time.Since(t).Seconds()) }

// The log lives in the git folder: never in a commit, and replaced on every run.
func save(root, name string, out []byte) string {
	p, err := gitx.Save(root, "repokit/"+unsafeName.ReplaceAllString(name, "_")+".log", out)
	if err != nil {
		return ""
	}
	return p
}

func missingDeps(root string, code int, out string) bool {
	if !detect.Exists(root, "package.json") || detect.Exists(root, "node_modules") || detect.Exists(root, ".pnp.cjs") {
		return false
	}
	return code == 127 || strings.Contains(out, "command not found") ||
		strings.Contains(out, "to get access to the TypeScript compiler") || strings.Contains(out, "Cannot find module")
}
