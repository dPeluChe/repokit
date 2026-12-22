package agent

import (
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

const (
	unknown   = "\x00" // what only the shell can tell: a value, or the folder we are in
	space     = "\x01" // where the shell cuts an unquoted variable into words
	maxValues = 512    // a word can take, before giving up on it
	maxDirs   = 64
)

// state is what running a command can change for the next one.
type state struct {
	dirs  []string
	vars  map[string][]string
	args  [][]string // of the function we are in
	funcs map[string][]function
	over  bool // it left: nothing after it runs
}

func (s state) fork() state {
	return state{slices.Clone(s.dirs), maps.Clone(s.vars), slices.Clone(s.args), maps.Clone(s.funcs), s.over}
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
	if b.over {
		return a
	}
	if a.over {
		return b
	}
	out := state{dirs: either(a.dirs, b.dirs), vars: map[string][]string{}, funcs: maps.Clone(a.funcs)}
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
	for i := range max(len(a.args), len(b.args)) {
		var values []string
		if i < len(a.args) {
			values = a.args[i]
		}
		if i < len(b.args) {
			values = either(values, b.args[i])
		}
		out.args = append(out.args, values)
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

// words are the arguments one word turns into, each with everything it can be: braces, "$@" and
// unquoted variables with spaces make several.
func (p *parser) words(w *syntax.Word) (out [][]string) {
	if e, _ := only(w); e != nil && e.Param != nil && e.Param.Value == "@" && len(p.args) > 0 {
		return p.args
	}
	parts := []*syntax.Word{w}
	if lit := w.Lit(); lit == "" || strings.Contains(lit, "{") {
		split := *w // SplitBraces writes in the word
		syntax.SplitBraces(&split)
		if parts = braces(&split); parts == nil {
			return [][]string{{unknown}}
		}
	}
	for _, part := range parts {
		_, bare := only(part)
		var columns [][]string
		for _, v := range p.expand(part) {
			fields := []string{v}
			if strings.Contains(v, space) {
				fields = strings.FieldsFunc(v, func(r rune) bool { return string(r) == space })
			} else if v == "" && bare {
				continue // `$SUDO git push` with nothing in SUDO is `git push`
			}
			for i, field := range fields {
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

// only is the variable that is a whole word, and whether it has no quotes.
func only(w *syntax.Word) (e *syntax.ParamExp, bare bool) {
	if len(w.Parts) != 1 {
		return nil, false
	}
	if q, ok := w.Parts[0].(*syntax.DblQuoted); ok && len(q.Parts) == 1 {
		e, _ = q.Parts[0].(*syntax.ParamExp)
		return e, false
	}
	e, bare = w.Parts[0].(*syntax.ParamExp)
	return e, bare
}

// braces is every word that {a,b} and {1..3} make, or nil when there are too many. Ours, because
// expand.Braces has no limit and 20 pairs take seconds.
func braces(w *syntax.Word) []*syntax.Word {
	all := []*syntax.Word{{}}
	for _, part := range w.Parts {
		options := []*syntax.Word{{Parts: []syntax.WordPart{part}}}
		if b, ok := part.(*syntax.BraceExp); ok && b.Sequence {
			options = sequence(b)
		} else if ok {
			options = nil
			for _, e := range b.Elems {
				made := braces(e)
				if made == nil {
					return nil
				}
				options = append(options, made...)
			}
		}
		if len(options) == 0 || len(all)*len(options) > maxValues {
			return nil
		}
		var next []*syntax.Word
		for _, a := range all {
			for _, o := range options {
				next = append(next, &syntax.Word{Parts: slices.Concat(a.Parts, o.Parts)})
			}
		}
		all = next
	}
	return all
}

func sequence(b *syntax.BraceExp) (all []*syntax.Word) {
	first, last := b.Elems[0].Lit(), b.Elems[1].Lit()
	from, err1 := strconv.Atoi(first)
	to, err2 := strconv.Atoi(last)
	write := strconv.Itoa
	if err1 != nil || err2 != nil {
		if len(first) != 1 || len(last) != 1 {
			return nil
		}
		from, to = int(first[0]), int(last[0])
		write = func(n int) string { return string(rune(n)) }
	} else if len(first) > 1 && first[0] == '0' || len(last) > 1 && last[0] == '0' {
		width := max(len(first), len(last))
		write = func(n int) string { return fmt.Sprintf("%0*d", width, n) }
	}
	step := 1
	if len(b.Elems) > 2 {
		n, _ := strconv.Atoi(b.Elems[2].Lit())
		step = max(n, -n, 1)
	}
	if from > to {
		step = -step
	}
	for n := from; (step > 0) == (n <= to) || n == to; n += step {
		if len(all) == maxValues {
			return nil
		}
		all = append(all, &syntax.Word{Parts: []syntax.WordPart{&syntax.Lit{Value: write(n)}}})
	}
	return all
}

var (
	userHome = regexp.MustCompile(`^~([\w.-]*)(/|$)`)
	blanks   = regexp.MustCompile(`\s+`)

	escape       = regexp.MustCompile(`(?s)\\(.)`)
	escapeQuoted = regexp.MustCompile("(?s)\\\\([$`\"\\\\])")
)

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
				escaped := escape
				if quoted {
					escaped = escapeQuoted
				}
				then([]string{escaped.ReplaceAllString(s, "$1")})
			case *syntax.SglQuoted:
				then([]string{part.Value})
			case *syntax.DblQuoted:
				add(part.Parts, true)
			case *syntax.ParamExp:
				values := slices.Clone(p.param(part))
				for i, v := range values {
					if !quoted {
						values[i] = blanks.ReplaceAllString(v, space)
					}
				}
				then(values)
			case *syntax.CmdSubst:
				if source(part, p.in.src) == "$(pwd)" {
					then(p.dirs)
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

func (p *parser) param(e *syntax.ParamExp) []string {
	plain := e.Param != nil && !e.Length && !e.Width && !e.Excl && e.Index == nil && e.Slice == nil && e.Repl == nil && e.Names == 0
	if plain && e.Exp != nil {
		plain = slices.Contains([]syntax.ParExpOperator{syntax.ErrorUnset, syntax.ErrorUnsetOrNull, syntax.DefaultUnset, syntax.DefaultUnsetOrNull}, e.Exp.Op)
	}
	if plain && e.Param.Value == "PWD" {
		return p.dirs
	}
	if plain && len(p.args) > 0 {
		if e.Param.Value == "@" || e.Param.Value == "*" {
			return slices.Concat(p.args...)
		}
		if i, err := strconv.Atoi(e.Param.Value); err == nil && i > 0 && i <= len(p.args) {
			return p.args[i-1]
		}
	}
	if plain {
		if v := p.vars[e.Param.Value]; len(v) > 0 {
			return v
		}
	}
	return []string{unknown}
}
