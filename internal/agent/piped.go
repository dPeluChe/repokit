package agent

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"mvdan.cc/sh/v3/expand"
	"mvdan.cc/sh/v3/syntax"
)

var (
	zeroOctal = regexp.MustCompile(`(?s)\\(?:0[0-7]{3}|.)`)
	// an escape, or a verb: %2$-*.*s
	directive = regexp.MustCompile(`(?s)\\(?:[0-7]{1,3}|x[0-9a-fA-F]{1,2}|u[0-9a-fA-F]{1,4}|U[0-9a-fA-F]{1,8}|.)|%(?:(\d+)\$)?([-+ #0\x27]*)(\*|\d*)(\.(\*|-?\d*))?[hlLjqtz]*?([a-zA-Z%])`)
)

// unescaped reads \n, \x67 and \147, and the \0147 of echo and %b.
func unescaped(s string) string {
	s = zeroOctal.ReplaceAllStringFunc(s, func(e string) string {
		if len(e) == 5 {
			return `\` + e[2:]
		}
		return e
	})
	s, _, _ = expand.Format(nil, s, nil)
	return s
}

// printed is the text that echo, printf and cat write in a command, when it is in the command itself. A filter after
// them can change it, so this is the most that can come out.
func (p *parser) printed(s *syntax.Stmt) string {
	var out strings.Builder
	syntax.Walk(s, func(n syntax.Node) bool {
		s, ok := n.(*syntax.Stmt)
		if !ok {
			return true
		}
		c, ok := s.Cmd.(*syntax.CallExpr)
		if !ok {
			return true
		}
		args := p.toCall(c).args
		if len(args) == 0 {
			return false
		}
		switch text := args[1:]; args[0] {
		case "echo", "print":
			for len(text) > 0 && strings.HasPrefix(text[0], "-") {
				text = text[1:]
			}
			out.WriteString(unescaped(strings.Join(text, " ")) + "\n")
		case "printf":
			if len(text) > 0 && text[0] == "--" {
				text = text[1:]
			}
			if len(text) > 0 {
				out.WriteString(formatted(text[0], text[1:]) + "\n")
			}
		case "cat", "tee":
			for _, r := range s.Redirs {
				if r.Hdoc != nil {
					out.WriteString(p.text(r.Hdoc) + "\n")
				} else if r.Op == syntax.WordHdoc {
					out.WriteString(p.text(r.Word) + "\n")
				}
			}
		}
		return false
	})
	return out.String()
}

const widest = 1000 // a width pads with spaces, and more of them say nothing

// formatted is what printf writes: it starts the format again while there are values.
func formatted(format string, values []string) string {
	var out strings.Builder
	for {
		all, named := values, 0 // the last one that a %2$s asks for
		next := func() (v string) {
			if len(values) > 0 {
				v, values = values[0], values[1:]
			}
			return v
		}
		number := func(s string) int {
			if s == "*" {
				s = next()
			}
			n, _ := strconv.Atoi(s)
			return max(-widest, min(n, widest))
		}
		out.WriteString(directive.ReplaceAllStringFunc(format, func(part string) string {
			m := directive.FindStringSubmatch(part)
			at, flags, width, dot, most, verb := m[1], m[2], number(m[3]), m[4] != "", number(m[5]), m[6]
			switch verb {
			case "":
				return unescaped(part)
			case "%":
				return "%"
			case "c":
				dot, most = true, 1
			}
			var v string
			if at == "" {
				v = next()
			} else if n, _ := strconv.Atoi(at); n > 0 && n <= len(all) {
				v, named = all[n-1], max(named, n)
			}
			if verb == "b" {
				v = unescaped(v)
			}
			if dot && most >= 0 && strings.Contains("sbc", verb) {
				v = v[:min(most, len(v))]
			}
			if width < 0 || strings.Contains(flags, "-") {
				return fmt.Sprintf("%-*s", max(width, -width), v)
			}
			return fmt.Sprintf("%*s", width, v)
		}))
		values = all[max(named, len(all)-len(values)):]
		if len(values) == 0 || len(values) == len(all) || out.Len() > 1<<16 {
			return out.String()
		}
	}
}

// readsInput tells whether a shell with these arguments runs what comes through the pipe: it has no script and no -c.
func readsInput(args []string) bool {
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "-" || a == "--" || slices.Contains([]string{"/dev/stdin", "/dev/fd/0", "/proc/self/fd/0"}, a):
		case inline.MatchString(a):
			return false
		case strings.HasPrefix(a, "-") && strings.HasSuffix(a, "s") && !strings.HasPrefix(a, "--"):
			return true // the words after it are its $1, $2
		case slices.Contains([]string{"-o", "+o", "-O", "+O"}, a):
			i++
		case a == "" || a[0] != '-' && a[0] != '+':
			return false
		}
	}
	return true
}
