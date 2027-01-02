package agent

import (
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

var (
	verb    = regexp.MustCompile(`%[-+ #0-9.]*[a-zA-Z]`)
	escapes = strings.NewReplacer(`\\`, `\`, `\n`, "\n", `\t`, "\t", `\x20`, " ", `\040`, " ")
)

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
			out.WriteString(escapes.Replace(strings.Join(text, " ")) + "\n")
		case "printf":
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

// formatted is what printf writes: it starts the format again while there are values.
func formatted(format string, values []string) string {
	var out strings.Builder
	for {
		left := len(values)
		out.WriteString(verb.ReplaceAllStringFunc(escapes.Replace(format), func(string) string {
			if len(values) == 0 {
				return ""
			}
			v := values[0]
			values = values[1:]
			return escapes.Replace(v)
		}))
		if len(values) == 0 || len(values) == left {
			return out.String()
		}
	}
}

// readsInput tells whether a shell with these arguments runs what comes through the pipe: it has no script and no -c.
func readsInput(args []string) bool {
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "-" || a == "--" || a == "/dev/stdin":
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
