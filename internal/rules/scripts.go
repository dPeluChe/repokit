package rules

import (
	"fmt"
	"iter"
	"regexp"
	"slices"
	"strings"

	"github.com/dPeluChe/repokit/internal/gitx"
)

// Finders are the commands that look for a process by its name or its port.
const Finders = "pgrep|pidof|lsof|fuser|ps"

var (
	scriptPath = regexp.MustCompile(`(^|/)(package\.json|[^/]*[Mm]akefile|[Jj]ustfile|Taskfile\.ya?ml)$|\.(mk|sh|bash|zsh)$|(^|/)(scripts|bin)/[^/.]+$`)

	// by its parent, its group or a PID file: those are its own, and `kill -0` or `ps -p` only ask
	own      = regexp.MustCompile(`\b(pkill|pgrep)\s+(-\S+\s+)*(-[PFg]|--(parent|pidfile|pgroup))\b|\bkill\s+-0\b|\bps\s+(-\S+\s+|\w+=\s+)*-p\b|\bdocker\b[^|;&]*\bps\b`)
	byName   = regexp.MustCompile(`(^|[;&|(){"'` + "`" + `]|\b(then|do|else|if|while|until|sudo|exec|xargs|timeout|cmd:)(\s+(-\S+|\d\S*))*\s)\s*[@!-]*\s*(pkill\s|killall\s|fuser\s+(-\S*k)|((npx|bunx|yarn|pnpm)\s+((dlx|exec|-\S+)\s+)*)?kill-port(@\S+)?\s)`)
	byPort   = regexp.MustCompile(`\b(` + Finders + `)\b(([^|;&]|>&)+\|)+[^|;&]*(;\s*do\s+)?\bkill\b|\bkill\b[^;|]*(\$\$?\(|` + "`" + `)\s*(` + Finders + `)\b|(\$\$?\(|` + "`" + `)\s*(` + Finders + `)\b.*[;&]\s*(do\s+)?kill\b`)
	aComment = regexp.MustCompile(`^\s*(#|//)|^\s*[@-]*(echo|printf)\b([^;&|(` + "`" + `]*|\s*("[^"$` + "`" + `]*"|'[^']*')\s*(>&2)?)$`)
)

// StopsByName lists the lines that a change adds to a script and that stop whatever has a name or a
// port: on a machine with more than one session, that is somebody else's work too.
func StopsByName(diff string, files []string) (out []string) {
	for l := range newLines(diff) {
		if !slices.Contains(files, l.File) || !scriptPath.MatchString(l.File) || testPath.MatchString(l.File) || aComment.MatchString(l.Text) {
			continue
		}
		if text := own.ReplaceAllString(l.Text, "own"); byName.MatchString(text) || byPort.MatchString(text) {
			out = append(out, fmt.Sprintf("%s:%d  %s", l.File, l.Line, short(l.Text)))
		}
	}
	return out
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
	if len(kept) == 0 || fork == "" {
		return kept, nil, nil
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
		file := ""
		for l := range diffLines(diff) {
			if l.Sign == 0 && strings.HasPrefix(l.Text, "+++ ") {
				file = headName(l.Text)
			} else if l.Sign == '+' && !yield(newLine{file, l.Text, l.Line}) {
				return
			}
		}
	}
}
