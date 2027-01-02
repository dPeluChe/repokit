package agent

import (
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"github.com/dPeluChe/repokit/internal/rules"
)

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

// elsewhere are the variables that send git to another config: one with no hooks, or one that turns them off.
var elsewhere = []string{"GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM", "XDG_CONFIG_HOME", "HOME"}

func (p *parser) add(k call) {
	if len(k.full) > len(k.args) { // unwrap took words from the front
		k.full = k.full[len(k.full)-len(k.args):]
	}
	k.dirs = p.dirs
	k.off = p.off || slices.Contains(k.env, Off)
	for _, name := range elsewhere { // set by an earlier command
		if v := p.vars[name]; len(v) > 0 && slices.Contains(p.sent, name) && !slices.ContainsFunc(k.env, func(e string) bool { return strings.HasPrefix(e, name+"=") }) {
			i := slices.IndexFunc(v, func(v string) bool { return v != p.place.Home })
			k.env = append(k.env, name+"="+v[max(i, 0)])
		}
	}
	p.calls = append(p.calls, k)
	p.builtin(k)
}

func (p *parser) parse(src string) {
	if p.depth >= maxDepth {
		p.lost = true
		return
	}
	p.depth++
	found := map[string]bool{}
	for _, lang := range []syntax.LangVariant{syntax.LangBash, syntax.LangZsh} { // macOS agents write for both
		file, rest := read(src, lang)
		maps.Copy(found, listed(file, src))
		p.within(&script{src, found}, file)
		src = rest
	}
	p.byHand(src)
	p.depth--
}

// read is what a shell runs of a text with an error in it: the commands before it. The rest starts at the error.
func read(src string, lang syntax.LangVariant) (file *syntax.File, rest string) {
	file = &syntax.File{}
	for s, err := range syntax.NewParser(syntax.Variant(lang)).StmtsSeq(strings.NewReader(src)) {
		if err != nil {
			end := uint(0)
			for i, s := range file.Stmts {
				cut := false // its heredoc comes after the error
				stop := end
				syntax.Walk(s, func(n syntax.Node) bool {
					if r, ok := n.(*syntax.Redirect); ok && r.Hdoc == nil && (r.Op == syntax.Hdoc || r.Op == syntax.DashHdoc) {
						cut = true
					}
					if n != nil { // a heredoc ends after the command that it is for
						stop = max(stop, n.End().Offset())
					}
					return true
				})
				if cut {
					file.Stmts = file.Stmts[:i]
					break
				}
				end = stop
			}
			return file, src[min(int(end), len(src)):]
		}
		file.Stmts = append(file.Stmts, s)
	}
	return file, ""
}

// exports is true for what gives a variable to the commands that run later: without it they do not see it.
func exports(name string, options []string) bool {
	return name == "export" || slices.ContainsFunc(options, func(o string) bool {
		return strings.HasPrefix(o, "-") && strings.Contains(o, "x")
	})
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
		var options []string
		for _, a := range n.Args {
			if a.Name == nil {
				options = append(options, p.text(a.Value))
			}
		}
		sends := exports(n.Variant.Value, options)
		for _, a := range n.Args {
			if a.Name == nil {
				continue
			}
			if sends {
				p.sent = either(p.sent, []string{a.Name.Value})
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
	for _, values := range turns {
		p.vars[it.Name.Value] = values
		p.stmts(n.Do)
		p.state = join(p.state, p.broke)
	}
	p.broke = outer
}

// loop reads a body until another turn brings nothing new; past a few turns the folder is unknown.
func (p *parser) loop(cond, do []*syntax.Stmt) {
	outer := p.broke
	p.broke = nowhere()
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
}

func (p *parser) stmt(n *syntax.Stmt) bool {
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
	var texts []string
	for _, r := range n.Redirs {
		if r.Hdoc != nil {
			texts = append(texts, p.text(r.Hdoc))
		} else if r.Op == syntax.WordHdoc {
			texts = append(texts, p.text(r.Word))
		}
	}
	p.launch(p.calls[len(p.calls)-1], texts, func(i int, e string) {
		if i < len(c.Assigns) {
			p.set(c.Assigns[i])
		} else { // of `env D=x`
			name, value, _ := strings.Cut(e, "=")
			p.vars[name] = []string{value}
		}
	})
}

// launch follows a command into what it runs here: the text of a shell, or a function. The texts are its input.
func (p *parser) launch(k call, texts []string, set func(i int, e string)) {
	off := p.off
	p.off = k.off
	before := p.fork()
	var scoped []string // D=x in front counts for this command only
	for i, e := range k.env {
		name, _, _ := strings.Cut(e, "=")
		scoped = append(scoped, name)
		set(i, e)
	}
	sent := p.sent
	p.sent = either(sent, scoped)
	switch name := k.name(); {
	case name == "eval":
		p.parse(strings.Join(k.args[1:], " "))
	case isShell(name):
		p.apart(func() {
			if i := slices.IndexFunc(k.args, inline.MatchString); i > 0 && i+1 < len(k.args) {
				p.args = k.full[min(i+3, len(k.full)):] // the word after the script is its $0
				p.parse(k.args[i+1])
			}
			for _, text := range texts {
				p.parse(text)
			}
		})
	default:
		p.run(p.funcs[name], k.full[1:])
	}
	p.restore(scoped, before)
	p.sent = slices.DeleteFunc(slices.Clone(p.sent), func(name string) bool {
		return slices.Contains(scoped, name) && !slices.Contains(sent, name)
	})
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
	before, broke, back, local := p.fork(), p.broke, p.back, p.local
	after := nowhere()
	for _, f := range funcs {
		p.state = before.fork()
		if !p.running[f.body] {
			p.running[f.body] = true
			p.args, p.back, p.local = args, nowhere(), map[string]bool{}
			p.within(f.in, f.body)
			delete(p.running, f.body)
			p.state = join(p.state, p.back)
			p.args = before.args
			p.restore(slices.Collect(maps.Keys(p.local)), before)
		}
		after = join(after, p.state)
	}
	p.state, p.broke, p.back, p.local = after, broke, back, local
	p.depth--
}
