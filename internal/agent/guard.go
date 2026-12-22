// Package agent stops a coding agent before it runs a destructive command or writes a secret.
package agent

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// Off is the way out a person can approve for one command.
const Off = "REPOKIT_GUARD=off"

// verdict is empty when the command may run.
type verdict struct{ What, Instead string }

// command reads the shell command the way a shell does, so text inside quotes, a commit
// message or a heredoc is never taken for a command.
func command(src string) (verdict, bool) {
	calls, off := parse(src)
	if off {
		return verdict{}, false
	}
	for _, c := range calls {
		if v := judge(c); v.What != "" {
			return v, true
		}
	}
	return verdict{}, false
}

type call struct {
	env  []string // NAME=value before the command
	args []string
	sub  []string // source of the command substitutions in the arguments
	// an argument is a variable that holds processes found by name or port
	found bool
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

func parse(src string) (calls []call, off bool) {
	file, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(src), "")
	if err != nil { // zsh-only syntax: split it by hand rather than let it through
		for _, words := range split(src) {
			k := fromFields(words)
			off = off || slices.Contains(k.env, Off)
			calls = append(calls, k)
		}
		return calls, off
	}
	found := listed(file, src)
	nested := func(s string) {
		more, o := parse(s)
		calls, off = append(calls, more...), off || o
	}
	syntax.Walk(file, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.DeclClause:
			for _, a := range n.Args {
				if a.Name != nil {
					calls = append(calls, call{env: []string{assign(a)}})
				}
			}
		case *syntax.Stmt:
			c, ok := n.Cmd.(*syntax.CallExpr)
			if !ok {
				return true
			}
			k := toCall(c, src, found)
			off = off || slices.Contains(k.env, Off)
			calls = append(calls, k)
			if len(k.args) == 0 {
				return true
			}
			switch base := path.Base(k.args[0]); {
			case base == "eval":
				nested(strings.Join(k.args[1:], " "))
			case isShell(base):
				if i := slices.IndexFunc(k.args, func(a string) bool { return regexp.MustCompile(`^-[a-z]*c$`).MatchString(a) }); i > 0 && i+1 < len(k.args) {
					nested(k.args[i+1])
				}
				for _, r := range n.Redirs {
					if r.Hdoc != nil {
						nested(text(r.Hdoc))
					} else if r.Op == syntax.WordHdoc {
						nested(text(r.Word))
					}
				}
			}
		}
		return true
	})
	return calls, off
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

func judge(c call) verdict {
	for _, e := range c.env {
		name, value, _ := strings.Cut(e, "=")
		if (name == "LEFTHOOK" || name == "HUSKY") && (value == "0" || value == "false") || strings.HasPrefix(name, "GIT_CONFIG_") && hookSetting(value) {
			return verdict{e + " turns the git hooks off", keepHooks}
		}
	}
	if len(c.args) == 0 {
		return verdict{}
	}
	switch args := c.args[1:]; path.Base(c.args[0]) {
	case "git":
		v, writes := git(args)
		if writes && slices.ContainsFunc(c.env, func(e string) bool { return strings.HasPrefix(e, "GIT_CONFIG_GLOBAL=") }) {
			return verdict{"another global git config leaves the hooks out", keepHooks}
		}
		return v
	case "repokit":
		if len(args) > 0 && args[0] == "uninstall" {
			return verdict{"repokit uninstall takes the hooks out of every repo", keepHooks}
		}
	case "docker":
		return docker(args)
	case "docker-compose":
		return compose(args)
	case "pkill", "killall":
		return verdict{path.Base(c.args[0]) + " stops processes by name", stopByPID}
	case "kill":
		if c.found || slices.ContainsFunc(c.sub, finder.MatchString) {
			return verdict{"kill with a list of processes found by name or port", stopByPID}
		}
	}
	return verdict{}
}

const (
	keepHooks = "Let the hooks run and fix what they report. If a hook is wrong, say so; do not go around it."
	stopByPID = "Other sessions work on this machine: stop only the exact PID of a process you started."
)

// subcommand drops the options before a subcommand; the ones in values take the next word.
func subcommand(args []string, values ...string) []string {
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		if slices.Contains(values, args[0]) && len(args) > 1 {
			args = args[1:]
		}
		args = args[1:]
	}
	return args
}

func docker(args []string) verdict {
	args = subcommand(args, "-c", "--context", "-H", "--host", "--config", "-l", "--log-level")
	if len(args) < 2 {
		return verdict{}
	}
	if args[0] == "compose" {
		return compose(args[1:])
	}
	filtered := slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "--filter") })
	if args[1] == "prune" && args[0] != "builder" && args[0] != "buildx" && !filtered {
		return verdict{"docker prune reaches every project on this machine", "Filter it: --filter label=project=<project>"}
	}
	return verdict{}
}

func compose(args []string) verdict {
	args = subcommand(args, "-f", "--file", "-p", "--project-name", "--profile", "--env-file", "--project-directory",
		"--progress", "--parallel", "--ansi")
	if len(args) > 0 && args[0] == "down" && (slices.Contains(args, "-v") || slices.Contains(args, "--volumes")) {
		return verdict{"docker compose down -v deletes the volumes", "`docker compose stop` keeps the data."}
	}
	return verdict{}
}
