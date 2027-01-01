// Package report turns the output of any linter into one short format for agents.
package report

import (
	"cmp"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const (
	maxFindings = 20
	maxEqual    = 3 // the same message more times is said once
	maxMessage  = 200
	tailLines   = 15
)

type finding struct {
	File, Line, Col, Msg string
	Warning              bool
}

var (
	ansi = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]|\x1b\][^\x07]*\x07`)

	// file:12:3: message (go, golangci-lint, mypy, ruff concise, swiftc, tsc --pretty)
	colon = regexp.MustCompile(`^\s*([^\s:][^:]*[./][^:]*):(\d+)(?::(\d+))?(?::| -)\s+(\S.*)$`)
	// file(12,3): message (tsc)
	paren = regexp.MustCompile(`^(\S.*)\((\d+),(\d+)\): (.+)$`)
	// a path line, then "  12:3  error  message  rule" (eslint)
	underPath = regexp.MustCompile(`^\s*(\d+):(\d+)\s+((?i:error|warning)):?\s+(.+)$`)
	// message, then " --> file:12:3" (cargo, ruff) or " ,-[file:12:3]" (oxlint)
	arrow = regexp.MustCompile(`^\s*(?:-->\s+|[,╭][-─]+\[)(.+?):(\d+):(\d+)\]?$`)
	// file:12:3 rule ━━━, then the message (biome)
	banner = regexp.MustCompile(`^(\S+?):(\d+):(\d+)\s+(\S+).*━`)
	// In file line 12: ... ^-- SC2086 (info): message (shellcheck)
	inFile = regexp.MustCompile(`^In (.+) line (\d+):$`)
	caret  = regexp.MustCompile(`^\s*\^-+\^?\s+(SC\d+ \(\w+\): .+)$`)

	mark  = regexp.MustCompile(`^\s*([!×✖x⚠])\s+(.+)$`)
	soft  = regexp.MustCompile(`(?i)^(?:SC\d+ \()?(warning|warn|note|info|style)\b|^\w+Warning:`)
	cause = regexp.MustCompile(`^(error(\[\w+\])?|fatal error):`)
	// rustc prints the whole command of a link that failed: hundreds of object files
	linkerCall = regexp.MustCompile(`^\s*(= note:\s+)?(\w+="[^"]*" )*"[^" ]*" "[^"]*" "`)
	multiGap   = regexp.MustCompile(`\s{2,}`)
)

// parse finds the problems in out, errors first. Paths inside root become relative.
func parse(root, out string) []finding {
	var fs []finding
	seen := map[finding]bool{}
	var path, inPath, inLine, header string
	var py pytest
	headerSoft, pending := false, -1
	add := func(file, line, col, msg string, warning bool) {
		f := finding{relative(root, file), line, col, clip(multiGap.ReplaceAllString(strings.TrimSpace(msg), "  ")), warning}
		if !seen[f] || file == "" {
			seen[f] = true
			fs = append(fs, f)
		}
	}
	failed := func(f *finding) {
		if f != nil {
			add(f.File, f.Line, "", f.Msg, false)
		}
	}
	for _, line := range strings.Split(strip(out), "\n") {
		line = strings.TrimRight(line, " \r")
		if f, own := py.read(line); own {
			failed(f)
		} else if m := banner.FindStringSubmatch(line); m != nil {
			add(m[1], m[2], m[3], m[4], false)
			pending = len(fs) - 1
		} else if m := arrow.FindStringSubmatch(line); m != nil {
			if header != "" { // rustc repeats the arrow for its notes
				add(m[1], m[2], m[3], header, headerSoft)
				header = ""
			}
		} else if m := paren.FindStringSubmatch(line); m != nil {
			add(m[1], m[2], m[3], m[4], soft.MatchString(m[4]))
		} else if m := colon.FindStringSubmatch(line); m != nil {
			add(m[1], m[2], m[3], m[4], soft.MatchString(m[4]))
		} else if m := underPath.FindStringSubmatch(line); m != nil && path != "" {
			add(path, m[1], m[2], m[4], strings.EqualFold(m[3], "warning"))
		} else if m := inFile.FindStringSubmatch(line); m != nil {
			inPath, inLine = m[1], m[2]
		} else if m := caret.FindStringSubmatch(line); m != nil && inPath != "" {
			add(inPath, inLine, "", m[1], soft.MatchString(m[1]))
		} else if m := mark.FindStringSubmatch(line); m != nil {
			warning := m[1] == "!" || m[1] == "⚠"
			if pending >= 0 {
				fs[pending].Msg, fs[pending].Warning = clip(fs[pending].Msg+": "+m[2]), warning
				pending = -1
			} else {
				header, headerSoft = m[2], warning
			}
		} else if line != "" && line[0] != ' ' && line[0] != '\t' {
			path, header, headerSoft = line, line, soft.MatchString(line)
		}
	}
	failed(py.end())
	slices.SortStableFunc(fs, func(a, b finding) int { return rank(a) - rank(b) })
	return fs
}

func rank(f finding) int {
	if f.Warning {
		return 1
	}
	return 0
}

// Failure is what an agent reads when a check fails. rerun and log go at the end.
func Failure(name, cmd, seconds, root, out, rerun, log string) string {
	fs := parse(root, out)
	errs := 0
	for _, f := range fs {
		errs += 1 - rank(f)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "FAIL %s  ", name)
	if len(fs) > 0 {
		fmt.Fprintf(&b, "%s, %s  ", count(errs, "error"), count(len(fs)-errs, "warning"))
	}
	fmt.Fprintf(&b, "%s  (%s)\n", seconds, cmd)
	left := len(fs)
	for i, same := range repeated(fs) {
		if i == maxFindings {
			fmt.Fprintf(&b, "  ... %d more in the full output\n", left)
			break
		}
		left -= len(same)
		if len(same) == 1 {
			fmt.Fprintf(&b, "  %s  %s\n", same[0].at(), same[0].Msg)
			continue
		}
		fmt.Fprintf(&b, "  %d times  %s\n    %s", len(same), same[0].Msg, same[0].at())
		for _, f := range same[1:min(len(same), maxFindings)] {
			b.WriteString(", " + f.at())
		}
		if more := len(same) - maxFindings; more > 0 {
			fmt.Fprintf(&b, " and %d more", more)
		}
		b.WriteString("\n")
	}
	if errs == 0 { // nothing recognized, or only warnings: the real reason may be in the tail
		for _, l := range Tail(out) {
			fmt.Fprintf(&b, "  | %s\n", l)
		}
	}
	fmt.Fprintf(&b, "Run again: %s\n", rerun)
	if log != "" {
		fmt.Fprintf(&b, "Full output: %s\n", log)
	}
	return b.String()
}

func (f finding) at() string {
	if f.File == "" {
		return "(no place)"
	}
	if f.Col != "" {
		return f.File + ":" + f.Line + ":" + f.Col
	}
	return f.File + ":" + f.Line
}

// repeated puts together the findings with one message, such as a service that is off, and puts them
// before the others of its kind.
func repeated(fs []finding) (out [][]finding) {
	same := map[finding][]finding{}
	what := func(f finding) finding { return finding{Msg: f.Msg, Warning: f.Warning} }
	for _, f := range fs {
		same[what(f)] = append(same[what(f)], f)
	}
	given := map[finding]bool{}
	for _, f := range fs {
		if all := same[what(f)]; len(all) <= maxEqual {
			out = append(out, []finding{f})
		} else if !given[what(f)] {
			given[what(f)] = true
			out = append(out, all)
		}
	}
	slices.SortStableFunc(out, func(a, b []finding) int {
		return cmp.Or(rank(a[0])-rank(b[0]), len(b)-len(a))
	})
	return out
}

func count(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

func Tail(out string) []string {
	var ls []string
	for _, l := range strings.Split(strip(out), "\n") {
		if l = strings.TrimRight(l, " \r"); l != "" && !linkerCall.MatchString(l) {
			ls = append(ls, clip(l))
		}
	}
	rest := max(0, len(ls)-tailLines)
	if i := slices.IndexFunc(ls[:rest], cause.MatchString); i >= 0 { // what came first is why
		return append([]string{ls[i]}, ls[rest+1:]...)
	}
	return ls[rest:]
}

// strip removes terminal colors and links.
func strip(s string) string { return ansi.ReplaceAllString(s, "") }

func relative(root, file string) string {
	if filepath.IsAbs(file) {
		if r, err := filepath.Rel(root, file); err == nil && !strings.HasPrefix(r, "..") {
			return r
		}
	}
	return strings.TrimPrefix(file, "./")
}

func clip(s string) string {
	if r := []rune(s); len(r) > maxMessage {
		return string(r[:maxMessage]) + "..."
	}
	return s
}

// List prints the first lines, indented, and how many are left.
func List(w io.Writer, lines []string, most int) {
	for i, l := range lines {
		if i == most {
			fmt.Fprintf(w, "  ... %d more\n", len(lines)-i)
			return
		}
		fmt.Fprintf(w, "  %s\n", l)
	}
}
