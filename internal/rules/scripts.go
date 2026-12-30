package rules

import (
	"fmt"
	"iter"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/dPeluChe/repokit/internal/gitx"
)

var (
	scriptPath = regexp.MustCompile(`(^|/)(package\.json|[^/]*Makefile|[Jj]ustfile|Taskfile\.ya?ml)$|\.(mk|sh|bash|zsh)$|(^|/)(scripts|bin)/[^/.]+$`)
	workflow   = regexp.MustCompile(`^\.github/workflows/[^/]+\.ya?ml$`)

	// `pkill -P` stops the children of one process and `pkill -F` the one of a PID file: those are its own
	byName   = regexp.MustCompile(`(^|[;&|({"'` + "`" + `]|\b(then|do|else|sudo|exec|xargs)\s)\s*[@-]*(pkill\s+(-[^PF\s]\S*\s+)*[^-\s]|killall\s|fuser\s+(-\S*k)|(npx|bunx|pnpm dlx)\s+(-y\s+)?kill-port\b|kill-port\s)`)
	byPort   = regexp.MustCompile(`\b(lsof|pgrep|pidof|fuser)\b.*\|.*\bkill\b|\bkill\b[^;|]*(\$\$?\(|` + "`" + `)\s*(lsof|pgrep|pidof|fuser)\b`)
	aComment = regexp.MustCompile(`^\s*(#|//)|^\s*[@-]*(echo|printf)\b[^;&|]*$`)
)

// StopsByName lists the lines that a change adds to a script and that stop whatever has a name or a
// port: on a machine with more than one session, that is somebody else's work too.
func StopsByName(diff string) (out []string) {
	for l := range newLines(diff) {
		if scriptPath.MatchString(l.File) && !testPath.MatchString(l.File) && !aComment.MatchString(l.Text) && (byName.MatchString(l.Text) || byPort.MatchString(l.Text)) {
			out = append(out, fmt.Sprintf("%s:%d  %s", l.File, l.Line, short(l.Text)))
		}
	}
	return out
}

// Endless lists the CI jobs that are new since fork and have no time limit.
func Endless(root, fork string, files []string) (out []string, err error) {
	files = slices.DeleteFunc(slices.Clone(files), func(f string) bool { return !workflow.MatchString(f) })
	if len(files) == 0 {
		return nil, nil
	}
	var specs []string
	for _, f := range files {
		specs = append(specs, fork+":"+f)
	}
	before, err := gitx.Blobs(root, specs)
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		b, _ := os.ReadFile(filepath.Join(root, f)) // a deleted file has no jobs
		was := jobs(before[fork+":"+f])
		now := jobs(string(b))
		for _, name := range slices.Sorted(maps.Keys(now)) {
			if _, old := was[name]; !old && now[name] {
				out = append(out, path.Clean(f)+"  "+name)
			}
		}
	}
	return out, nil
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
		if text := strings.TrimSpace(l.Text); l.File == ".gitleaksignore" && text != "" && !aComment.MatchString(text) {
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
		file, at := "", 0
		for l := range strings.SplitSeq(diff, "\n") {
			if name, ok := strings.CutPrefix(l, "+++ "); ok {
				file = strings.TrimPrefix(strings.TrimSuffix(name, "\t"), "b/")
			} else if m := hunk.FindStringSubmatch(l); m != nil {
				at, _ = strconv.Atoi(m[1])
			} else if text, ok := strings.CutPrefix(l, "+"); ok {
				if !yield(newLine{file, text, at}) {
					return
				}
				at++
			}
		}
	}
}
