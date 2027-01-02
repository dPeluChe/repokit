package agent

import (
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const maxDirs = 64

var allExport = regexp.MustCompile(`^-[a-zA-Z]*a`) // set -a

// state is what running a command can change for the next one.
type state struct {
	dirs  []string   // where we may be
	prev  []string   // where `cd -` goes
	stack [][]string // of pushd
	vars  map[string][]string
	sent  []string   // the variables that the commands it runs get too
	every bool       // and every new one: set -a
	args  [][]string // of the function we are in
	funcs map[string][]function
	over  bool // it left: nothing after it runs
}

// fork is a copy to go another way from; lists are never changed in place.
func (s state) fork() state {
	s.vars, s.funcs = maps.Clone(s.vars), maps.Clone(s.funcs)
	return s
}

// nowhere is no way at all: joined with another one, it leaves that one.
func nowhere() state {
	return state{vars: map[string][]string{}, funcs: map[string][]function{}, over: true}
}

func either[T comparable](a, b []T) []T {
	a = slices.Clone(a)
	for _, v := range b {
		if !slices.Contains(a, v) {
			a = append(a, v)
		}
	}
	return a
}

// join is where we stand after one of two ways, not knowing which.
func join(a, b state) state {
	// when both ways left, the one that was somewhere still says where: what follows is read all the
	// same, because only the shell knows for sure that it does not run
	if a.over && (!b.over || len(a.dirs) == 0) {
		return b
	}
	if b.over {
		return a
	}
	out := state{dirs: either(a.dirs, b.dirs), prev: either(a.prev, b.prev), sent: either(a.sent, b.sent), every: a.every || b.every, stack: byPlace(a.stack, b.stack), args: byPlace(a.args, b.args),
		vars: map[string][]string{}, funcs: maps.Clone(a.funcs)}
	if len(out.dirs) > maxDirs {
		out.dirs = append(out.dirs[:maxDirs], unknown)
	}
	for _, m := range []map[string][]string{a.vars, b.vars} {
		for name := range m {
			x, y := a.vars[name], b.vars[name]
			if len(x) == 0 || len(y) == 0 {
				y = append(slices.Clone(y), unknown)
			}
			out.vars[name] = either(x, y)
		}
	}
	for name, f := range b.funcs {
		out.funcs[name] = either(out.funcs[name], f)
	}
	return out
}

// byPlace joins two lists, the first with the first and so on.
func byPlace(a, b [][]string) (out [][]string) {
	if len(a) < len(b) {
		a, b = b, a
	}
	for i, values := range a {
		if i < len(b) {
			values = either(values, b[i])
		}
		out = append(out, values)
	}
	return out
}

// restore gives names the value they had before.
func (p *parser) restore(names []string, before state) {
	for _, name := range names {
		if v, ok := before.vars[name]; ok {
			p.vars[name] = v
		} else {
			delete(p.vars, name)
		}
	}
}

// builtin is what a command of the shell itself changes in it.
func (p *parser) builtin(k call) {
	name := k.name()
	was := p.dirs
	top := len(p.stack) - 1
	switch name {
	case "cd":
		back := len(k.args) == 2 && k.args[1] == "-"
		if p.dirs = p.place.cd(k); back && len(p.prev) > 0 {
			p.dirs = p.prev
		}
	case "pushd":
		p.stack, p.dirs = append(slices.Clip(p.stack), was), p.place.cd(k)
	case "popd":
		if top < 0 { // it stays, unless the stack is from another command
			p.dirs = append(slices.Clip(was), unknown)
			break
		}
		p.dirs, p.stack = p.stack[top], p.stack[:top]
	case "read", "unset":
		for _, a := range k.args[1:] {
			p.vars[a] = []string{unknown}
			if name == "unset" && a != "HOME" && slices.Contains(elsewhere, a) {
				delete(p.vars, a)
				p.sent = slices.DeleteFunc(slices.Clone(p.sent), func(s string) bool { return s == a && !p.every })
			}
		}
	case "set":
		if slices.ContainsFunc(k.args[1:], func(a string) bool { return a == "allexport" || allExport.MatchString(a) }) {
			p.sent, p.every = either(p.sent, elsewhere), true
		}
		if i := slices.Index(k.args, "--"); i > 0 {
			p.args = k.full[i+1:]
		} else if len(k.args) > 1 && !strings.HasPrefix(k.args[1], "-") && !strings.HasPrefix(k.args[1], "+") {
			p.args = k.full[1:]
		}
	case "shift":
		n := 1
		if len(k.args) > 1 {
			n, _ = strconv.Atoi(k.args[1])
		}
		p.args = p.args[min(max(n, 0), len(p.args)):]
	case "return":
		p.back = join(p.back, p.fork())
		p.over = true
	case "break", "continue":
		p.broke = join(p.broke, p.fork())
		p.over = true
	case "exit":
		p.over = true
	}
	if name == "cd" || name == "pushd" || name == "popd" {
		p.prev = was
	}
}
