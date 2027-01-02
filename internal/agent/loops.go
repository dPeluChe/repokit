package agent

import (
	"reflect"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// names are the ones of a loop or a function: zsh takes several, and a function with none.
func names(one *syntax.Lit, several []*syntax.Lit) (all []string) {
	if one != nil {
		several = []*syntax.Lit{one}
	}
	for _, n := range several {
		all = append(all, n.Value)
	}
	return all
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
	each := names(it.Name, it.Names)
	if len(turns) == 0 || len(turns) > maxExact || slices.ContainsFunc(all, func(v string) bool { return strings.Contains(v, unknown) }) {
		for _, name := range each {
			p.vars[name] = append(slices.Clone(all), unknown)
		}
		p.loop(nil, n.Do)
		return
	}
	outer := p.broke
	p.broke = nowhere()
	for some := range slices.Chunk(turns, len(each)) {
		for i, name := range each {
			if p.vars[name] = []string{""}; i < len(some) {
				p.vars[name] = some[i]
			}
		}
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
