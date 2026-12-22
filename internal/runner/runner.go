// Package runner runs a project's own checks and reports them in one format.
package runner

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/detect"
	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/report"
)

var unsafeName = regexp.MustCompile(`[^\w.-]+`)

// Run executes the checks in order and reports whether all passed. Only the problems are
// printed, plus one line when everything is fine; each adds a line per check, as evidence.
func Run(w io.Writer, root string, checks []config.Check, each bool) bool {
	if len(checks) == 0 {
		return true
	}
	env := append(gitx.CleanEnv(root), "NO_COLOR=1")
	start := time.Now()
	var passed []string
	ok, hinted := true, false
	for _, c := range checks {
		t := time.Now()
		cmd := exec.Command("sh", "-c", c.Cmd)
		cmd.Dir, cmd.Env = root, env
		out, err := cmd.CombinedOutput()
		if err == nil {
			passed = append(passed, c.Name)
			if each {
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
	if ok && !each {
		fmt.Fprintf(w, "repokit ok: %s in %s\n", strings.Join(passed, ", "), seconds(start))
	}
	return ok
}

func seconds(t time.Time) string { return fmt.Sprintf("%.0fs", time.Since(t).Seconds()) }

// The log lives in the git folder: never in a commit, and replaced on every run.
func save(root, name string, out []byte) string {
	p, err := gitx.Path(root, "repokit/"+unsafeName.ReplaceAllString(name, "_")+".log")
	if err != nil {
		return ""
	}
	if os.MkdirAll(filepath.Dir(p), 0o755) != nil || os.WriteFile(p, out, 0o600) != nil {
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
