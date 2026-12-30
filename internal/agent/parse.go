package agent

import (
	"maps"
	"path"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"github.com/dPeluChe/repokit/internal/rules"
)

type call struct {
	env  []string   // NAME=value before the command
	args []string   // its words; what only the shell knows reads as "_"
	full [][]string // everything each word can be: a loop gives a variable several values
	sub  []string   // source of the command substitutions in the arguments
	// an argument is a variable that holds processes found by name or port
	found bool
	off   bool     // it carries the way out
	other bool     // another program launches it: `sudo exit` leaves nothing
	dirs  []string // where it may run; "" is a folder only the shell knows
}

var finder = regexp.MustCompile(`\b(` + rules.Finders + `)\b`)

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
	broke   state // where a `break` or `continue` left the loop we are in
	back    state // where a `return` left the function we are in
	local   map[string]bool
	loops   int // we are in, inside the function we are in
	place   Place
	calls   []call
	in      *script
	running map[*syntax.Stmt]bool // a function that calls itself is read once
	off     bool                  // everything here was launched with the way out in front
	depth   int
	steps   int
	lost    bool // it nests or repeats too much to read to the end
}

type script struct {
	src   string
	found map[string]bool
}

type function struct {
	body *syntax.Stmt
	in   *script
}

const (
	maxDepth = 8     // of eval, bash -c and functions inside each other
	maxSteps = 20000 // commands read, each time a loop or a function repeats one
	maxExact = 16    // turns of a loop to follow one by one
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
	p.builtin(k)
}

func (p *parser) parse(src string) {
	if p.depth >= maxDepth {
		p.lost = true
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
		p.within(&script{src, listed(file, src)}, file)
	}
	p.depth--
}

// within walks a node that comes from another source than the current one.
func (p *parser) within(in *script, n syntax.Node) {
	old := p.in
	p.in = in
	p.walk(n)
	p.in = old
}

func (p *parser) walk(n syntax.Node) { syntax.Walk(n, p.visit) }

// apart runs what cannot change the shell it is in: a subshell, one side of a pipe.
func (p *parser) apart(run func()) {
	before, broke, back := p.fork(), p.broke, p.back
	run()
	p.state, p.broke, p.back = before, broke, back
}

func (p *parser) aside(list ...*syntax.Stmt) { p.apart(func() { p.stmts(list) }) }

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
		p.funcs[n.Name.Value] = []function{{body, p.in}}
		p.apart(func() {
			p.dirs, p.args = []string{unknown}, nil
			p.walk(body)
		})
		for _, b := range slices.Backward(rest) {
			if b.Op == syntax.AndStmt {
				p.walk(b.Y)
			} else {
				p.aside(b.Y)
			}
		}
		return false
	case *syntax.IfClause:
		if len(n.Cond) == 0 { // the parser writes `else` as an if with no condition
			p.stmts(n.Then)
			return false
		}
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
		p.loop(n.Cond, n.Do)
		return false
	case *syntax.ForClause:
		p.turns(n)
		return false
	case *syntax.DeclClause:
		for _, a := range n.Args {
			if a.Name == nil {
				continue
			}
			scoped := n.Variant.Value != "export" && n.Variant.Value != "readonly"
			if scoped {
				p.local[a.Name.Value] = true
			}
			if !a.Naked {
				p.set(a)
				p.add(call{env: []string{p.assign(a)}})
			} else if scoped {
				p.vars[a.Name.Value] = []string{unknown}
			}
		}
	case *syntax.Stmt:
		return p.stmt(n)
	}
	return true
}

// turns follows a `for`: turn by turn when it is short and its words are known.
func (p *parser) turns(n *syntax.ForClause) {
	it, ok := n.Loop.(*syntax.WordIter)
	if !ok {
		p.loop(nil, n.Do)
		return
	}
	var turns [][]string
	for _, w := range it.Items {
		p.walk(w)
		turns = append(turns, p.words(w)...)
	}
	all := slices.Concat(turns...)
	if len(turns) == 0 || len(turns) > maxExact || slices.ContainsFunc(all, func(v string) bool { return strings.Contains(v, unknown) }) {
		p.vars[it.Name.Value] = append(all, unknown)
		p.loop(nil, n.Do)
		return
	}
	outer := p.broke
	p.broke = nowhere()
	p.loops++
	for _, values := range turns {
		p.vars[it.Name.Value] = values
		p.stmts(n.Do)
		p.state = join(p.state, p.broke)
	}
	p.broke = outer
	p.loops--
}

// loop reads a body until another turn brings nothing new; past a few turns the folder is unknown.
func (p *parser) loop(cond, do []*syntax.Stmt) {
	outer := p.broke
	p.broke = nowhere()
	p.loops++
	after := p.fork()
	settled := false
	for turn := 0; turn < 3 && !settled; turn++ {
		p.stmts(cond)
		tested := p.fork()
		p.stmts(do)
		next := join(join(after, tested), join(p.state, p.broke))
		settled = reflect.DeepEqual(next, after)
		after = next
		p.state = after.fork()
	}
	if !settled {
		p.dirs = append(slices.Clip(p.dirs), unknown)
	}
	p.broke = outer
	p.loops--
}

func (p *parser) stmt(n *syntax.Stmt) bool {
	if p.over {
		return false
	}
	if p.steps++; p.steps > maxSteps {
		p.lost = true
		return false
	}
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
	if p.over {
		return []failure{{p.fork(), false}}
	}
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
	before := p.fork()
	var scoped []string // D=x in front counts for this command only
	for i, e := range k.env {
		name, value, _ := strings.Cut(e, "=")
		scoped = append(scoped, name)
		if i < len(c.Assigns) {
			p.set(c.Assigns[i])
		} else { // of `env D=x`
			p.vars[name] = []string{value}
		}
	}
	switch name := k.name(); {
	case name == "eval":
		p.parse(strings.Join(k.args[1:], " "))
	case isShell(name):
		p.apart(func() {
			if i := slices.IndexFunc(k.args, inline.MatchString); i > 0 && i+1 < len(k.args) {
				p.args = k.full[min(i+3, len(k.full)):] // the word after the script is its $0
				p.parse(k.args[i+1])
			}
			for _, r := range n.Redirs {
				if r.Hdoc != nil {
					p.parse(p.text(r.Hdoc))
				} else if r.Op == syntax.WordHdoc {
					p.parse(p.text(r.Word))
				}
			}
		})
	default:
		p.run(p.funcs[name], k.full[1:])
	}
	p.restore(scoped, before)
	p.off = off
}

// run calls a function; there are several when only the shell knows which one was defined.
func (p *parser) run(funcs []function, args [][]string) {
	if len(funcs) == 0 {
		return
	}
	if p.depth >= maxDepth {
		p.lost = true
		return
	}
	p.depth++
	before, broke, back, local, loops := p.fork(), p.broke, p.back, p.local, p.loops
	after := nowhere()
	for _, f := range funcs {
		p.state = before.fork()
		if !p.running[f.body] {
			p.running[f.body] = true
			p.args, p.back, p.local, p.loops = args, nowhere(), map[string]bool{}, 0
			p.within(f.in, f.body)
			delete(p.running, f.body)
			p.state = join(p.state, p.back)
			p.args = before.args
			p.restore(slices.Collect(maps.Keys(p.local)), before)
		}
		after = join(after, p.state)
	}
	p.state, p.broke, p.back, p.local, p.loops = after, broke, back, local, loops
	p.depth--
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
