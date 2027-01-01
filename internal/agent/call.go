package agent

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

type call struct {
	env  []string   // NAME=value before the command
	args []string   // its words; what only the shell knows reads as "_"
	full [][]string // everything each word can be: a loop gives a variable several values
	sub  []string   // source of the command substitutions in the arguments
	// an argument is a variable that holds processes found by name or port
	found bool
	off   bool     // it carries the way out
	dirs  []string // where it may run; "" is a folder only the shell knows
}

func (c call) name() string {
	if len(c.args) == 0 {
		return ""
	}
	return path.Base(c.args[0])
}

var inline = regexp.MustCompile(`^-[a-z]*c$`) // bash -c, sh -lc

func isShell(name string) bool {
	return slices.Contains([]string{"sh", "bash", "zsh", "dash", "ksh"}, name)
}

func (p *parser) toCall(c *syntax.CallExpr) call {
	var k call
	for _, a := range c.Assigns {
		k.env = append(k.env, p.assign(a))
	}
	for _, w := range c.Args {
		for _, values := range p.words(w) {
			k.args, k.full = append(k.args, plain(values[0])), append(k.full, values)
		}
		syntax.Walk(w, func(n syntax.Node) bool {
			switch n := n.(type) {
			case *syntax.CmdSubst:
				k.sub = append(k.sub, source(n, p.in.src))
			case *syntax.ParamExp:
				k.found = k.found || n.Param != nil && p.in.found[n.Param.Value]
			}
			return true
		})
	}
	return unwrap(k)
}

func fromFields(f []string) call {
	var k call
	for len(f) > 0 && strings.Contains(f[0], "=") {
		k.env, f = append(k.env, f[0]), f[1:]
	}
	k.args = f
	return unwrap(k)
}
