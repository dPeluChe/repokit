package agent

import (
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/expand"
	"mvdan.cc/sh/v3/syntax"
)

const (
	unknown   = "\x00" // what only the shell can tell
	space     = "\x01" // where the shell cuts an unquoted variable into words
	maxValues = 64     // of nested loops, before giving up on a word
)

// state is what running a command can change for the next one.
type state struct {
	dirs []string
	vars map[string][]string
	over bool // it left: nothing after it runs
}

func (s state) fork() state { return state{slices.Clone(s.dirs), maps.Clone(s.vars), s.over} }

// join is where we stand after one of two ways, not knowing which.
func join(a, b state) state {
	if a.over {
		return b
	}
	if b.over {
		return a
	}
	either := func(x, y []string) []string {
		x = slices.Clone(x)
		for _, v := range y {
			if !slices.Contains(x, v) {
				x = append(x, v)
			}
		}
		return x
	}
	out := state{dirs: either(a.dirs, b.dirs), vars: map[string][]string{}}
	for _, m := range []map[string][]string{a.vars, b.vars} {
		for name := range m {
			x, y := a.vars[name], b.vars[name]
			if len(x) == 0 || len(y) == 0 {
				y = append(slices.Clone(y), unknown)
			}
			out.vars[name] = either(x, y)
		}
	}
	return out
}

func (p *parser) set(a *syntax.Assign) {
	if a.Append || a.Array != nil || a.Index != nil {
		p.vars[a.Name.Value] = []string{unknown}
		return
	}
	values := p.expand(a.Value)
	for i, v := range values {
		values[i] = strings.ReplaceAll(v, space, " ")
	}
	p.vars[a.Name.Value] = values
}

func (p *parser) assign(a *syntax.Assign) string { return a.Name.Value + "=" + p.text(a.Value) }

// text is a word as one string: its first value.
func (p *parser) text(w *syntax.Word) string { return plain(p.expand(w)[0]) }

func plain(s string) string { return strings.NewReplacer(unknown, "_", space, " ").Replace(s) }

// words are the arguments one word turns into, each with everything it can be: braces and
// unquoted variables with spaces make several.
func (p *parser) words(w *syntax.Word) (out [][]string) {
	parts := []*syntax.Word{w}
	if lit := w.Lit(); lit == "" || strings.Contains(lit, "{") {
		split := *w // SplitBraces writes in the word
		if syntax.SplitBraces(&split); !slices.ContainsFunc(split.Parts, sequence) {
			parts = expand.Braces(&split)
		}
	}
	for _, part := range parts {
		var columns [][]string
		for _, v := range p.expand(part) {
			for i, field := range strings.Split(v, space) {
				if i == len(columns) {
					columns = append(columns, nil)
				}
				columns[i] = append(columns[i], field)
			}
		}
		out = append(out, columns...)
	}
	return out
}

func sequence(p syntax.WordPart) bool { b, ok := p.(*syntax.BraceExp); return ok && b.Sequence }

var userHome = regexp.MustCompile(`^~([\w.-]*)(/|$)`)

// expand is every value a word can take, without its quotes, as far as this command alone tells.
func (p *parser) expand(w *syntax.Word) []string {
	if w == nil {
		return []string{""}
	}
	all := []string{""}
	then := func(next []string) {
		if len(all)*len(next) > maxValues {
			all = []string{unknown}
			return
		}
		var out []string
		for _, a := range all {
			for _, b := range next {
				out = append(out, a+b)
			}
		}
		all = out
	}
	var add func([]syntax.WordPart, bool)
	add = func(parts []syntax.WordPart, quoted bool) {
		for i, part := range parts {
			switch part := part.(type) {
			case *syntax.Lit:
				s := part.Value
				if m := userHome.FindStringSubmatch(s); i == 0 && !quoted && m != nil {
					if s = s[1+len(m[1]):]; m[1] == "" {
						then(p.vars["HOME"])
					} else {
						then([]string{path.Join(path.Dir(p.place.Home), m[1])})
					}
				}
				then([]string{strings.ReplaceAll(s, `\`, "")})
			case *syntax.SglQuoted:
				then([]string{part.Value})
			case *syntax.DblQuoted:
				add(part.Parts, true)
			case *syntax.ParamExp:
				values := slices.Clone(p.param(part))
				for i, v := range values {
					if f := strings.Fields(v); !quoted && len(f) > 1 {
						values[i] = strings.Join(f, space)
					}
				}
				then(values)
			case *syntax.CmdSubst:
				if source(part, p.src) == "$(pwd)" {
					then(p.here())
				} else {
					then([]string{unknown})
				}
			default:
				then([]string{unknown})
			}
		}
	}
	add(w.Parts, false)
	return all
}

func (p *parser) here() (dirs []string) {
	for _, d := range p.dirs {
		if d == "" {
			d = unknown
		}
		dirs = append(dirs, d)
	}
	return dirs
}

func (p *parser) param(e *syntax.ParamExp) []string {
	plain := e.Param != nil && !e.Length && !e.Width && !e.Excl && e.Index == nil && e.Slice == nil && e.Repl == nil && e.Names == 0
	if plain && e.Exp != nil {
		plain = slices.Contains([]syntax.ParExpOperator{syntax.ErrorUnset, syntax.ErrorUnsetOrNull, syntax.DefaultUnset, syntax.DefaultUnsetOrNull}, e.Exp.Op)
	}
	if plain && e.Param.Value == "PWD" {
		return p.here()
	}
	if plain {
		if v := p.vars[e.Param.Value]; len(v) > 0 {
			return v
		}
	}
	return []string{unknown}
}
