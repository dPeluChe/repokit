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

var finder = regexp.MustCompile(`\b(pgrep|pidof|lsof|ps)\b`)

func source(n syntax.Node, src string) string { return src[n.Pos().Offset():n.End().Offset()] }

// listed are the variables filled by a command that looks for processes: PID=$(lsof ...),
// for p in $(pgrep ...).
func listed(file *syntax.File, src string) map[string]bool {
	vars := map[string]bool{}
	finds := func(w *syntax.Word) (yes bool) {
		if w != nil {
			syntax.Walk(w, func(n syntax.Node) bool {
				s, ok := n.(*syntax.CmdSubst)
				yes = yes || ok && finder.MatchString(source(s, src))
				return true
			})
		}
		return yes
	}
	syntax.Walk(file, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.Assign:
			if n.Name != nil && finds(n.Value) {
				vars[n.Name.Value] = true
			}
		case *syntax.WordIter:
			if slices.ContainsFunc(n.Items, finds) {
				vars[n.Name.Value] = true
			}
		}
		return true
	})
	return vars
}

// parser follows a command the way a shell runs it, as far as the text alone tells.
type parser struct {
	state
	place Place
	calls []call
	funcs map[string]*function
	src   string
	found map[string]bool
	off   bool // everything here was launched with the way out in front
	depth int
}

type function struct {
	body    *syntax.Stmt
	src     string
	found   map[string]bool
	running bool // a function that calls itself is read once
}

const (
	maxDepth = 8    // of eval, bash -c and functions inside each other
	maxCalls = 5000 // before reading no more of them
)

func (c call) name() string {
	if len(c.args) == 0 {
		return ""
	}
	return path.Base(c.args[0])
}

func (p *parser) add(k call) {
	if len(k.full) > len(k.args) { // unwrap took words from the front
		k.full = k.full[len(k.full)-len(k.args):]
	}
	k.dirs = p.dirs
	k.off = p.off || slices.Contains(k.env, Off)
	p.calls = append(p.calls, k)
	switch k.name() {
	case "cd", "pushd":
		p.dirs = p.place.cd(k)
	case "exit", "return", "break", "continue":
		p.over = true
	}
}

func (p *parser) parse(src string) {
	if p.depth >= maxDepth || len(p.calls) >= maxCalls {
		return
	}
	p.depth++
	file, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(src), "")
	if err != nil { // zsh-only syntax: split it by hand rather than let it through
		for _, words := range split(src) {
			k := fromFields(words)
			for _, w := range k.args {
				if strings.ContainsAny(w, "$`~") {
					w = unknown
				}
				k.full = append(k.full, []string{w})
			}
			p.add(k)
		}
	} else {
		p.within(src, listed(file, src), file)
	}
	p.depth--
}

// within walks a node that comes from another source than the current one.
func (p *parser) within(src string, found map[string]bool, n syntax.Node) {
	oldSrc, oldFound := p.src, p.found
	p.src, p.found = src, found
	p.walk(n)
	p.src, p.found = oldSrc, oldFound
}

func (p *parser) walk(n syntax.Node) { syntax.Walk(n, p.visit) }

// aside runs what cannot change the shell it is in: a subshell, one side of a pipe.
func (p *parser) aside(list ...*syntax.Stmt) {
	before := p.fork()
	p.stmts(list)
	p.state = before
}

func (p *parser) stmts(list []*syntax.Stmt) {
	for _, s := range list {
		p.walk(s)
	}
}

func (p *parser) visit(n syntax.Node) bool {
	switch n := n.(type) {
	case *syntax.Subshell:
		p.aside(n.Stmts...)
		return false
	case *syntax.CmdSubst:
		p.aside(n.Stmts...)
		return false
	case *syntax.FuncDecl: // the call runs it; here only what it does no matter where
		body := n.Body
		var rest []*syntax.BinaryCmd // the parser takes `f() { x; } && y` for a body with y in it
		for {
			b, ok := body.Cmd.(*syntax.BinaryCmd)
			if !ok || b.Op != syntax.AndStmt && b.Op != syntax.OrStmt {
				break
			}
			rest, body = append(rest, b), b.X
		}
		p.funcs[n.Name.Value] = &function{body: body, src: p.src, found: p.found}
		before := p.fork()
		p.dirs = []string{""}
		p.arguments(nil)
		p.walk(body)
		p.state = before
		for _, b := range slices.Backward(rest) {
			if b.Op == syntax.AndStmt {
				p.walk(b.Y)
			} else {
				p.aside(b.Y)
			}
		}
		return false
	case *syntax.IfClause:
		p.stmts(n.Cond)
		no := p.fork()
		p.stmts(n.Then)
		yes := p.state
		if p.state = no; n.Else != nil {
			p.walk(n.Else)
		}
		p.state = join(yes, p.state)
		return false
	case *syntax.CaseClause:
		before := p.fork()
		after := before
		for _, item := range n.Items {
			p.state = before.fork()
			p.stmts(item.Stmts)
			after = join(p.state, after)
		}
		p.state = after
		return false
	case *syntax.WhileClause:
		p.stmts(n.Cond)
		p.loop(n.Do)
		return false
	case *syntax.ForClause:
		if it, ok := n.Loop.(*syntax.WordIter); ok {
			var all []string
			for _, w := range it.Items {
				p.walk(w)
				all = append(all, slices.Concat(p.words(w)...)...)
			}
			p.vars[it.Name.Value] = all
		}
		p.loop(n.Do)
		return false
	case *syntax.DeclClause:
		for _, a := range n.Args {
			if a.Name != nil && !a.Naked {
				p.set(a)
				p.add(call{env: []string{p.assign(a)}})
			}
		}
	case *syntax.Stmt:
		return p.stmt(n)
	}
	return true
}

func (p *parser) loop(do []*syntax.Stmt) {
	before := p.fork()
	p.stmts(do)
	p.over = false
	p.state = join(p.state, before)
}

func (p *parser) stmt(n *syntax.Stmt) bool {
	if n.Background {
		front := *n
		front.Background = false
		p.aside(&front)
		return false
	}
	switch c := n.Cmd.(type) {
	case *syntax.CallExpr:
		p.call(c, n)
	case *syntax.BinaryCmd:
		if c.Op != syntax.AndStmt && c.Op != syntax.OrStmt {
			p.aside(c.X)
			p.aside(c.Y)
			return false
		}
		for _, f := range p.try(n) {
			if !f.cd {
				p.state = join(p.state, f.state)
			}
		}
		return false
	}
	return true
}

// failure is where a list stands when one of its commands fails. A failed cd counts only for
// what comes after `||`: anywhere else we take it that the folder is there.
type failure struct {
	state
	cd bool
}

// try runs a list as if everything went well, and returns how it can go wrong.
func (p *parser) try(n *syntax.Stmt) []failure {
	c, ok := n.Cmd.(*syntax.BinaryCmd)
	switch {
	case ok && c.Op == syntax.AndStmt:
		first := p.try(c.X)
		return append(first, p.try(c.Y)...)
	case ok && c.Op == syntax.OrStmt:
		failed := p.try(c.X)
		well := p.state
		p.state = failed[0].fork()
		for _, f := range failed[1:] {
			p.state = join(p.state, f.state)
		}
		failed = p.try(c.Y)
		p.state = join(well, p.state)
		return failed
	}
	before := p.fork()
	p.walk(n)
	if e, ok := n.Cmd.(*syntax.CallExpr); ok && len(e.Args) > 0 && p.text(e.Args[0]) == "cd" {
		return []failure{{before, true}}
	}
	return []failure{{p.fork(), false}}
}

func (p *parser) call(c *syntax.CallExpr, n *syntax.Stmt) {
	k := p.toCall(c)
	p.add(k)
	if len(k.args) == 0 {
		for _, a := range c.Assigns {
			p.set(a)
		}
		return
	}
	k = p.calls[len(p.calls)-1]
	off := p.off
	p.off = k.off
	switch name := k.name(); {
	case name == "eval":
		p.parse(strings.Join(k.args[1:], " "))
	case isShell(name):
		before := p.fork()
		if i := slices.IndexFunc(k.args, func(a string) bool { return regexp.MustCompile(`^-[a-z]*c$`).MatchString(a) }); i > 0 && i+1 < len(k.args) {
			p.parse(k.args[i+1])
		}
		for _, r := range n.Redirs {
			if r.Hdoc != nil {
				p.parse(p.text(r.Hdoc))
			} else if r.Op == syntax.WordHdoc {
				p.parse(p.text(r.Word))
			}
		}
		p.state = before
	default:
		if f := p.funcs[name]; f != nil && !f.running && p.depth < maxDepth && len(p.calls) < maxCalls {
			p.depth++
			f.running = true
			p.arguments(k.full[1:])
			p.within(f.src, f.found, f.body)
			p.arguments(nil)
			f.running, p.over = false, false
			p.depth--
		}
	}
	p.off = off
}

// arguments are $1, $2 and $@ of the function that runs now.
func (p *parser) arguments(full [][]string) {
	for _, n := range []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "@", "*"} {
		delete(p.vars, n)
	}
	for i, values := range full {
		if i < 9 {
			p.vars[string(rune('1'+i))] = values
		}
	}
	if len(full) > 0 {
		p.vars["@"] = slices.Concat(full...)
		p.vars["*"] = p.vars["@"]
	}
}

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
				k.sub = append(k.sub, source(n, p.src))
			case *syntax.ParamExp:
				k.found = k.found || n.Param != nil && p.found[n.Param.Value]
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
