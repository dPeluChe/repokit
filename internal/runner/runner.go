// Package runner runs a project's own checks and reports them in one format.
package runner

import (
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dPeluChe/repokit/internal/config"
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
	Missing string  `json:"missing,omitempty"` // the command that is not on this machine, when it failed for that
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
	start := time.Now()
	var passed []outcome
	ok, hinted := true, []string{}
	say := func(o outcome) {
		r := Result{Name: o.Name, Status: "pass", Command: o.Cmd, Seconds: o.took.Round(time.Millisecond).Seconds()}
		if o.err != nil {
			r.Status, r.Log, r.Missing = "fail", save(root, o.Name, o.out), notHere(o.code, o.out)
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
		fmt.Fprint(w, report.Failure(o.Name, o.Cmd, seconds(o.took), root, o.out, again(o.Name), r.Log))
		if with := install(root, o); with != "" {
			if !slices.Contains(hinted, with) {
				fmt.Fprintf(w, "Dependencies are not installed here: run `%s` first\n", with)
			}
			hinted = append(hinted, with)
		} else if r.Missing != "" {
			fmt.Fprintf(w, "%s stopped at a command that is not here (%s): a tool to install, or a wrong path in the check. It says nothing about the code\n", o.Name, r.Missing)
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
		go func() { ends[i] <- one(w, root, c) }()
	}
	for _, end := range ends {
		say(<-end)
	}
	for _, c := range rest {
		o := one(w, root, c)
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

func one(w io.Writer, root string, c config.Check) outcome {
	o := outcome{Check: c}
	done := func() {}
	cmd := exec.Command("sh", "-c", c.Cmd)
	cmd.Dir, cmd.Env, cmd.WaitDelay = root, Env(root, c.Cmd), 2*time.Second // for what it leaves running
	if c.Heavy {
		asked := time.Now()
		done = Turn(w, root, c.Name)
		o.waited = time.Since(asked)
		cmd.Env = InTurn(cmd.Env)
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

var (
	noCommand = regexp.MustCompile(`(?m)^\S*sh: (?:(?:line )?\d+: )?(\S+): (?:command )?not found$`)
	// make ends with 2 for this too, and the one of macOS starts a command of one word without a shell
	noneInMake = regexp.MustCompile(`(?m)^g?make(?:\[\d+\])?: (\S+): (?:No such file or directory|Command not found)\ng?make(?:\[\d+\])?: \*\*\* \[`)
	make127    = regexp.MustCompile(`(?m)^g?make(?:\[\d+\])?: \*\*\* \[.*\] Error 127$`)
)

// notHere is the command that a check did not find, or the exit code that says so.
func notHere(code int, out string) string {
	if m := noneInMake.FindStringSubmatch(out); m != nil {
		return m[1]
	}
	if code != 127 && !make127.MatchString(out) {
		return ""
	}
	if all := noCommand.FindAllStringSubmatch(out, -1); len(all) > 0 {
		return all[len(all)-1][1]
	}
	return "exit 127"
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

// SaidYes is set while the commands run by --yes: to which ones, and in which clone.
const SaidYes = "REPOKIT_SAID_YES"

// ByYes is true when nobody approved these commands and --yes runs them: running one again needs it too.
var ByYes bool

func again(name string) string {
	command := "repokit run " + Args([]string{name})
	if ByYes {
		command += " --yes"
	}
	return command
}

// Args are the names of checks as the arguments of a command: the repo wrote them, and a person copies it.
func Args(names []string) string {
	var words []string
	for _, n := range names {
		words = append(words, gitx.Word(n))
	}
	return strings.Join(words, " ")
}
