package rules

import (
	"fmt"
	"iter"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/dPeluChe/repokit/internal/gitx"
)

// Finders are the commands that look for a process by its name or its port.
const Finders = "pgrep|pidof|lsof|fuser|ps"

var (
	scriptPath = regexp.MustCompile(`(^|/)(package\.json|[^/]*[Mm]akefile|[Jj]ustfile|Taskfile\.ya?ml)$|\.(mk|sh|bash|zsh)$|(^|/)(scripts|bin)/[^/.]+$`)
	workflow   = regexp.MustCompile(`^\.github/workflows/[^/]+\.ya?ml$`)

	// by its parent, its group or a PID file: those are its own, and `kill -0` or `ps -p` only ask
	own      = regexp.MustCompile(`\b(pkill|pgrep)\s+(-\S+\s+)*(-[PFg]|--(parent|pidfile|pgroup))\b|\bkill\s+-0\b|\bps\s+(-\S+\s+|\w+=\s+)*-p\b|\bdocker\b[^|;&]*\bps\b`)
	byName   = regexp.MustCompile(`(^|[;&|(){"'` + "`" + `]|\b(then|do|else|if|while|until|sudo|exec|xargs|timeout|cmd:)(\s+(-\S+|\d\S*))*\s)\s*[@!-]*\s*(pkill\s|killall\s|fuser\s+(-\S*k)|((npx|bunx|yarn|pnpm)\s+((dlx|exec|-\S+)\s+)*)?kill-port(@\S+)?\s)`)
	byPort   = regexp.MustCompile(`\b(` + Finders + `)\b(([^|;&]|>&)+\|)+[^|;&]*(;\s*do\s+)?\bkill\b|\bkill\b[^;|]*(\$\$?\(|` + "`" + `)\s*(` + Finders + `)\b|(\$\$?\(|` + "`" + `)\s*(` + Finders + `)\b.*[;&]\s*(do\s+)?kill\b`)
	aComment = regexp.MustCompile(`^\s*(#|//)|^\s*[@-]*(echo|printf)\b([^;&|(` + "`" + `]*|\s*("[^"$` + "`" + `]*"|'[^']*')\s*(>&2)?)$`)
)

// StopsByName lists the lines that a change adds to a script and that stop whatever has a name or a
// port: on a machine with more than one session, that is somebody else's work too.
func StopsByName(diff string) (out []string) {
	for l := range newLines(diff) {
		if !scriptPath.MatchString(l.File) || testPath.MatchString(l.File) || aComment.MatchString(l.Text) {
			continue
		}
		if text := own.ReplaceAllString(l.Text, "own"); byName.MatchString(text) || byPort.MatchString(text) {
			out = append(out, fmt.Sprintf("%s:%d  %s", l.File, l.Line, short(l.Text)))
		}
	}
	return out
}

// Endless lists the CI jobs that are new since fork and have no time limit.
func Endless(root, fork string, files []string) (out []string, err error) {
	files, before, err := atFork(root, fork, files, workflow.MatchString)
	was, now := map[string]map[string]bool{}, map[string]map[string]bool{}
	moved := map[string]bool{} // the jobs of a file that is gone: they may be in one with a new name
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join(root, f))
		if was[f], now[f] = jobs(before[f]), jobs(string(b)); err != nil {
			maps.Copy(moved, was[f])
		}
	}
	for _, f := range files {
		for _, name := range slices.Sorted(maps.Keys(now[f])) {
			_, old := was[f][name]
			_, renamed := moved[name]
			if !old && !renamed && now[f][name] {
				out = append(out, f+"  "+name)
			}
		}
	}
	return out, err
}

// atFork keeps the files that match and gives the text each one had at the fork. A name with a new
// line would put the answers of git out of step.
func atFork(root, fork string, files []string, match func(string) bool) (kept []string, before map[string]string, err error) {
	var specs []string
	for _, f := range files {
		if match(f) && !strings.Contains(f, "\n") {
			kept, specs = append(kept, f), append(specs, fork+":"+f)
		}
	}
	if len(kept) == 0 {
		return nil, nil, nil
	}
	blobs, err := gitx.Blobs(root, specs)
	if err != nil {
		return nil, nil, err
	}
	before = map[string]string{}
	for i, f := range kept {
		before[f] = blobs[specs[i]]
	}
	return kept, before, nil
}

// jobs are the ones of a workflow, and whether each can run without an end. One that calls another
// workflow cannot have a limit of its own.
func jobs(text string) map[string]bool {
	var w struct {
		Jobs map[string]struct {
			Uses    string    `yaml:"uses"`
			Timeout yaml.Node `yaml:"timeout-minutes"`
		} `yaml:"jobs"`
	}
	if yaml.Unmarshal([]byte(text), &w) != nil { // GitHub says it better
		return nil
	}
	out := map[string]bool{}
	for name, j := range w.Jobs {
		out[name] = j.Uses == "" && j.Timeout.IsZero()
	}
	return out
}

// NewlyIgnored are the findings that a change tells the secret scan to leave out.
func NewlyIgnored(diff string) (out []string) {
	for l := range newLines(diff) {
		if text := strings.TrimSpace(l.Text); l.File == ".gitleaksignore" && text != "" && !strings.HasPrefix(text, "#") {
			out = append(out, text)
		}
	}
	return out
}

type newLine struct {
	File, Text string
	Line       int
}

// newLines are the lines that a -U0 diff adds.
func newLines(diff string) iter.Seq[newLine] {
	return func(yield func(newLine) bool) {
		file, at, left := "", 0, 0
		for l := range strings.SplitSeq(diff, "\n") {
			// the count of the hunk tells an added "++ x" from the name of a file
			if text, ok := strings.CutPrefix(l, "+"); ok && left > 0 {
				if !yield(newLine{file, text, at}) {
					return
				}
				at, left = at+1, left-1
			} else if name, ok := strings.CutPrefix(l, "+++ "); ok {
				file = strings.TrimPrefix(strings.TrimSuffix(name, "\t"), "b/")
			} else if m := hunk.FindStringSubmatch(l); m != nil {
				at, _ = strconv.Atoi(m[1])
				if left = 1; m[2] != "" {
					left, _ = strconv.Atoi(m[2])
				}
			}
		}
	}
}
