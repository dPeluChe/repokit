package agent

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"mvdan.cc/sh/v3/expand"
	"mvdan.cc/sh/v3/syntax"
)

const (
	unknown   = "\x00"           // what only the shell can tell: a value, or the folder we are in
	unread    = unknown + "\x03" // what stands in the command, and is too much to read
	space     = "\x01"           // where the shell cuts an unquoted variable into words
	maxValues = 512              // a word can take, before giving up on it
)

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

func plain(s string) string {
	return strings.NewReplacer(unread, "_", unknown, "_", space, " ").Replace(s)
}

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
			first := slices.IndexFunc(split.Parts, func(part syntax.WordPart) bool { _, ok := part.(*syntax.BraceExp); return ok })
			return [][]string{{p.expand(&syntax.Word{Parts: split.Parts[:max(first, 0)]})[0] + unread}}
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
			all = []string{unread}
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
				s := part.Value
				if part.Dollar { // $'\x2f'
					s, _ = expand.Literal(nil, &syntax.Word{Parts: []syntax.WordPart{part}})
				}
				then([]string{s})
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

// param is what a variable holds, with the few operators that appear in everyday paths.
func (p *parser) param(e *syntax.ParamExp) []string {
	if e.Flags != nil || e.NestedParam != nil || len(e.Modifiers) > 0 { // zsh: ${(f)x}, ${${x}}, ${x:h}
		return []string{unread}
	}
	if e.Param == nil || e.IsSet || e.Length || e.Width || e.Excl || e.Index != nil || e.Slice != nil || e.Repl != nil || e.Names != 0 {
		return []string{unknown}
	}
	name := e.Param.Value
	values := p.vars[name]
	if name == "PWD" {
		values = p.dirs
	} else if i, err := strconv.Atoi(name); err == nil && i > 0 && i <= len(p.args) {
		values = p.args[i-1]
	} else if name == "@" || name == "*" {
		values = slices.Concat(p.args...)
	}
	if len(values) == 0 {
		values = []string{unknown}
	}
	if e.Exp == nil {
		return values
	}
	word := p.expand(e.Exp.Word)
	switch op := e.Exp.Op; op {
	case syntax.ErrorUnset, syntax.ErrorUnsetOrNull:
		return values
	case syntax.AlternateUnset, syntax.AlternateUnsetOrNull:
		var out []string
		for _, v := range values {
			if v != "" || op == syntax.AlternateUnset {
				out = either(out, word)
			}
			if v == unknown || v == "" && op == syntax.AlternateUnsetOrNull {
				out = either(out, []string{""})
			}
		}
		return out
	case syntax.DefaultUnset, syntax.DefaultUnsetOrNull, syntax.AssignUnset, syntax.AssignUnsetOrNull:
		orNull := op == syntax.DefaultUnsetOrNull || op == syntax.AssignUnsetOrNull // with the colon
		var out []string
		for _, v := range values {
			if v == unknown || v == "" && orNull {
				out = either(out, word)
			}
			if v != "" || !orNull {
				out = either(out, []string{v})
			}
		}
		if op == syntax.AssignUnset || op == syntax.AssignUnsetOrNull {
			p.vars[name] = out
		}
		return out
	case syntax.RemSmallSuffix, syntax.RemLargeSuffix, syntax.RemSmallPrefix, syntax.RemLargePrefix:
		var out []string
		for _, v := range values {
			for _, w := range word {
				if strings.Contains(v+w, unknown) {
					v = unknown
				} else {
					v = trim(v, w, op)
				}
				out = append(out, v)
			}
		}
		return out
	}
	return []string{unknown}
}

// trim is ${v%w}, ${v%%w}, ${v#w} and ${v##w}. There `*` takes slashes too, unlike in path.Match.
func trim(v, w string, op syntax.ParExpOperator) string {
	flat := func(s string) string { return strings.ReplaceAll(s, "/", "\x02") }
	for n := range len(v) + 1 {
		if op == syntax.RemLargeSuffix || op == syntax.RemLargePrefix {
			n = len(v) - n
		}
		gone, rest := v[:n], v[n:]
		if op == syntax.RemSmallSuffix || op == syntax.RemLargeSuffix {
			rest, gone = v[:len(v)-n], v[len(v)-n:]
		}
		if ok, _ := path.Match(flat(w), flat(gone)); ok {
			return rest
		}
	}
	return v
}
