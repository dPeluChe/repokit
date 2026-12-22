package agent

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

type call struct {
	env  []string // NAME=value before the command
	args []string
	full [][]string // what each word can be, once its variables are read; the end lines up with args
	sub  []string   // source of the command substitutions in the arguments
	// an argument is a variable that holds processes found by name or port
	found bool

	opens, closes bool // a subshell: what `cd` does inside stays inside
}

// unknown stands for what only the shell can tell.
const unknown = "\x00"

// values are what argument i can be.
func (c call) values(i int) []string {
	if i += len(c.full) - len(c.args); i < 0 || i >= len(c.full) {
		return []string{unknown}
	}
	return c.full[i]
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

type parser struct {
	calls []call
	off   bool
	vars  map[string][]string
}

func (p *parser) add(k call) {
	p.off = p.off || slices.Contains(k.env, Off)
	p.calls = append(p.calls, k)
}

func (p *parser) parse(src string) {
	file, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(src), "")
	if err != nil { // zsh-only syntax: split it by hand rather than let it through
		for _, words := range split(src) {
			k := fromFields(words)
			for _, w := range words {
				if strings.ContainsAny(w, "$`~") {
					w = unknown
				}
				k.full = append(k.full, []string{w})
			}
			p.add(k)
		}
		return
	}
	found := listed(file, src)
	var open []bool // for each node we are in, whether it is a subshell
	syntax.Walk(file, func(n syntax.Node) bool {
		if n == nil {
			if open[len(open)-1] {
				p.calls = append(p.calls, call{closes: true})
			}
			open = open[:len(open)-1]
			return true
		}
		sub := false
		switch n := n.(type) {
		case *syntax.Subshell, *syntax.CmdSubst:
			sub = true
			p.calls = append(p.calls, call{opens: true})
		case *syntax.WordIter:
			p.vars[n.Name.Value] = nil
			for _, w := range n.Items {
				p.vars[n.Name.Value] = append(p.vars[n.Name.Value], p.expand(w)...)
			}
		case *syntax.DeclClause:
			for _, a := range n.Args {
				if a.Name != nil {
					p.set(a)
					p.add(call{env: []string{assign(a)}})
				}
			}
		case *syntax.Stmt:
			if c, ok := n.Cmd.(*syntax.CallExpr); ok {
				p.call(c, n, src, found)
			}
		}
		open = append(open, sub)
		return true
	})
}

func (p *parser) call(c *syntax.CallExpr, n *syntax.Stmt, src string, found map[string]bool) {
	k := toCall(c, src, found)
	if len(c.Args) == 0 {
		for _, a := range c.Assigns {
			p.set(a)
		}
	}
	for _, w := range c.Args {
		k.full = append(k.full, p.expand(w))
	}
	p.add(k)
	if len(k.args) == 0 {
		return
	}
	switch base := path.Base(k.args[0]); {
	case base == "eval":
		p.parse(strings.Join(k.args[1:], " "))
	case isShell(base):
		if i := slices.IndexFunc(k.args, func(a string) bool { return regexp.MustCompile(`^-[a-z]*c$`).MatchString(a) }); i > 0 && i+1 < len(k.args) {
			p.parse(k.args[i+1])
		}
		for _, r := range n.Redirs {
			if r.Hdoc != nil {
				p.parse(text(r.Hdoc))
			} else if r.Op == syntax.WordHdoc {
				p.parse(text(r.Word))
			}
		}
	}
}

func (p *parser) set(a *syntax.Assign) {
	if a.Append || a.Array != nil || a.Index != nil {
		p.vars[a.Name.Value] = []string{unknown}
	} else {
		p.vars[a.Name.Value] = p.expand(a.Value)
	}
}

const maxValues = 64 // of nested loops, before giving up on a word

// expand is every value a word can take, as far as this command alone tells.
func (p *parser) expand(w *syntax.Word) []string {
	if w == nil {
		return []string{""}
	}
	all := []string{""}
	then := func(next []string) {
		var out []string
		for _, a := range all {
			for _, b := range next {
				out = append(out, a+b)
			}
		}
		if all = out; len(all) > maxValues {
			all = []string{unknown}
		}
	}
	var add func([]syntax.WordPart, bool)
	add = func(parts []syntax.WordPart, quoted bool) {
		for i, part := range parts {
			switch part := part.(type) {
			case *syntax.Lit:
				s := part.Value
				if i == 0 && !quoted && (s == "~" || strings.HasPrefix(s, "~/")) {
					then(p.vars["HOME"])
					s = s[1:]
				}
				then([]string{strings.ReplaceAll(s, `\`, "")})
			case *syntax.SglQuoted:
				then([]string{part.Value})
			case *syntax.DblQuoted:
				add(part.Parts, true)
			case *syntax.ParamExp:
				then(p.param(part))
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
	if v, ok := []string(nil), false; plain {
		if v, ok = p.vars[e.Param.Value]; ok && len(v) > 0 {
			return v
		}
	}
	return []string{unknown}
}

func isShell(name string) bool {
	return slices.Contains([]string{"sh", "bash", "zsh", "dash", "ksh"}, name)
}

func toCall(c *syntax.CallExpr, src string, found map[string]bool) call {
	var k call
	for _, a := range c.Assigns {
		k.env = append(k.env, assign(a))
	}
	for _, w := range c.Args {
		k.args = append(k.args, text(w))
		syntax.Walk(w, func(n syntax.Node) bool {
			switch n := n.(type) {
			case *syntax.CmdSubst:
				k.sub = append(k.sub, source(n, src))
			case *syntax.ParamExp:
				k.found = k.found || n.Param != nil && found[n.Param.Value]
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

func assign(a *syntax.Assign) string {
	if a.Value == nil {
		return a.Name.Value + "="
	}
	return a.Name.Value + "=" + text(a.Value)
}

// text is a word without its quotes; what only the shell knows reads as "_".
func text(w *syntax.Word) string {
	if w == nil {
		return ""
	}
	var b strings.Builder
	var add func([]syntax.WordPart)
	add = func(parts []syntax.WordPart) {
		for _, p := range parts {
			switch p := p.(type) {
			case *syntax.Lit:
				b.WriteString(strings.ReplaceAll(p.Value, `\`, ""))
			case *syntax.SglQuoted:
				b.WriteString(p.Value)
			case *syntax.DblQuoted:
				add(p.Parts)
			default:
				b.WriteString("_")
			}
		}
	}
	add(w.Parts)
	return b.String()
}

// wrappers only launch the real command; each has the short options that take a value.
var wrappers = map[string]string{
	"sudo": "ugpCDhrTU", "env": "uSC", "command": "", "exec": "a", "nohup": "", "time": "fo", "nice": "n",
	"timeout": "sk", "xargs": "InPLsdEaJR", "trs": "", "rtk": "",
}

var (
	wrapperValues = []string{"--user", "--group", "--host", "--chdir", "--unset", "--signal", "--kill-after", "--max-args", "--max-procs", "--delimiter", "--arg-file"}
	launchers     = []string{"err", "proxy", "run", "raw", "diff", "benchmark"}
)

// unwrap finds the real command in `env A=1 git ...`, `xargs git ...`, `timeout 20 git ...`.
func unwrap(k call) call {
	for len(k.args) > 0 {
		name := path.Base(k.args[0])
		values, ok := wrappers[name]
		if !ok {
			return k
		}
		rest := k.args[1:]
		for len(rest) > 0 && (strings.HasPrefix(rest[0], "-") || (name == "env" || name == "sudo") && strings.Contains(rest[0], "=")) {
			a := rest[0]
			rest = rest[1:]
			switch {
			case name == "command" && strings.ContainsAny(a, "vV"): // it only asks where it is
				return call{env: k.env}
			case a[0] != '-':
				k.env = append(k.env, a)
			case len(rest) > 0 && (len(a) == 2 && strings.Contains(values, a[1:]) || slices.Contains(wrapperValues, a)):
				rest = rest[1:]
			}
		}
		if name == "timeout" && len(rest) > 0 {
			rest = rest[1:] // the duration
		}
		if (name == "trs" || name == "rtk") && len(rest) > 1 && slices.Contains(launchers, rest[0]) {
			rest = append([]string{name}, rest[1:]...) // `trs err git ...`, `trs err --json git ...`
		}
		if name == "xargs" {
			k.found = true // its arguments come from another command
		}
		k.args = rest
	}
	return k
}
