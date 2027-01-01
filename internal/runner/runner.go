// Package runner runs a project's own checks and reports them in one format.
package runner

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/detect"
	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/report"
)

var unsafeName = regexp.MustCompile(`[^\w.-]+`)

// outcome is how one check ended.
type outcome struct {
	config.Check
	out    string
	err    error
	code   int
	took   time.Duration
	waited time.Duration // for its turn: not what the check takes
}

// Result is how a check ended, for a program to read.
type Result struct {
	Name    string  `json:"name"`
	Status  string  `json:"status"` // pass, fail or skipped
	Command string  `json:"command"`
	Seconds float64 `json:"seconds"`
	Log     string  `json:"log,omitempty"`
}

// Run executes the checks and reports whether all passed: first the ones in together, at the same time,
// then the others in order. It prints the problems and one line with what passed; each adds a line per check, as evidence.
func Run(w io.Writer, root string, checks []config.Check, together []string, each bool) (results []Result, ok bool) {
	if len(checks) == 0 {
		return nil, true
	}
	w = &shared{w: w}
	defer folder(w, root, share, checks[0].Name, "`repokit doctor --lint` has broken files in this folder")()
	before, snapErr := gitx.Tree(root)
	env := noDownloads(root, Env(root))
	start := time.Now()
	var passed []outcome
	ok, hinted := true, false
	say := func(o outcome) {
		r := Result{Name: o.Name, Status: "pass", Command: o.Cmd, Seconds: o.took.Round(time.Millisecond).Seconds()}
		if o.err != nil {
			r.Status, r.Log = "fail", save(root, o.Name, o.out)
		}
		results = append(results, r)
		if o.err == nil {
			passed = append(passed, o)
			if each {
				fmt.Fprintf(w, "ok   %s  %s  (%s)\n", o.Name, seconds(o.took), o.Cmd)
			}
			return
		}
		ok = false
		fmt.Fprint(w, report.Failure(o.Name, o.Cmd, seconds(o.took), root, o.out, "repokit run "+o.Name, r.Log))
		if missingDeps(root, o.code, o.out) {
			if !hinted {
				fmt.Fprintf(w, "Dependencies are not installed here: run `%s` first\n", detect.InstallCmd(root))
			}
			hinted = true
		} else if o.code == 127 {
			fmt.Fprintf(w, "%s stopped at a command that is not here (exit 127): a tool to install, or a wrong path in the check. It says nothing about the code\n", o.Name)
		}
	}
	var group, rest []config.Check
	for _, c := range checks {
		if slices.Contains(together, c.Name) {
			group = append(group, c)
		} else {
			rest = append(rest, c)
		}
	}
	ends := make([]chan outcome, len(group))
	for i, c := range group {
		ends[i] = make(chan outcome, 1)
		go func() { ends[i] <- one(w, root, env, c) }()
	}
	for _, end := range ends {
		say(<-end)
	}
	for _, c := range rest {
		o := one(w, root, env, c)
		start = start.Add(o.waited)
		say(o)
	}
	if ok && !each {
		fmt.Fprintln(w, "repokit ok: "+summary(passed, time.Since(start)))
	} else if !each && len(passed) > 0 {
		fmt.Fprintf(w, "%d failed, %d passed: %s\n", len(checks)-len(passed), len(passed), times(passed))
	}
	// a check that rewrites files, or an edit in the meantime: nobody knows what it passed on
	if len(passed) > 0 && snapErr == nil {
		if after, err := gitx.Tree(root); err == nil && before == after {
			var done []config.Check
			for _, o := range passed {
				done = append(done, o.Check)
			}
			Passed(root, after, done)
		}
	}
	return results, ok
}

func one(w io.Writer, root string, env []string, c config.Check) outcome {
	o := outcome{Check: c}
	done := func() {}
	cmd := exec.Command("sh", "-c", c.Cmd)
	cmd.Dir, cmd.Env, cmd.WaitDelay = root, env, 2*time.Second // for what it leaves running
	if c.Heavy {
		asked := time.Now()
		done = turn(w, root, c.Name)
		o.waited = time.Since(asked)
		cmd.Env = append(slices.Clip(env), inTurn+"=1")
	}
	t := time.Now()
	out, err := cmd.CombinedOutput()
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil // the check itself ended well
	}
	o.took = time.Since(t)
	done()
	o.out, o.err, o.code = string(out), err, cmd.ProcessState.ExitCode()
	return o
}

func summary(passed []outcome, total time.Duration) string {
	if len(passed) == 1 {
		return passed[0].Name + " in " + seconds(total)
	}
	return times(passed) + " (" + seconds(total) + " in total)"
}

func times(passed []outcome) string {
	var each []string
	for _, o := range passed {
		each = append(each, o.Name+" "+seconds(o.took))
	}
	return strings.Join(each, ", ")
}

// shared lets checks that run at the same time write whole lines.
type shared struct {
	mu sync.Mutex
	w  io.Writer
}

func (s *shared) Write(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w.Write(b)
}

func seconds(d time.Duration) string { return fmt.Sprintf("%.0fs", d.Seconds()) }

// The log lives in the git folder: never in a commit, and replaced on every run.
func save(root, name, out string) string {
	p, err := gitx.Save(root, "repokit/"+unsafeName.ReplaceAllString(name, "_")+".log", []byte(out))
	if err != nil {
		return ""
	}
	return p
}

// notInstalled is a project with packages that nobody installed in this folder.
func notInstalled(root string) bool {
	return detect.HasPackages(root) && !detect.Exists(root, "node_modules") && !detect.Exists(root, ".pnp.cjs")
}

// noDownloads: with no node_modules, `npx tsc` gets a package from the network that is not TypeScript, and runs it.
func noDownloads(root string, env []string) []string {
	if os.Getenv("npm_config_yes") != "" || !notInstalled(root) {
		return env
	}
	return append(env, "npm_config_yes=false")
}

// noTool is what npm, npx, pnpm, yarn, bun and node say when a package is not here.
var noTool = regexp.MustCompile(`command not found|npx canceled due to missing packages|Command "[^"]+" not found|Script not found "|to get access to the TypeScript compiler|Cannot find module`)

func missingDeps(root string, code int, out string) bool {
	return notInstalled(root) && (code == 127 || noTool.MatchString(out))
}
