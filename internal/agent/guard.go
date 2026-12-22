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

// Command reads the shell command the way a shell does, so text inside quotes, a commit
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
}

func parse(src string) (calls []call, off bool) {
	file, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(src), "")
	if err != nil { // zsh-only syntax: split it by hand rather than let it through
		for _, part := range regexp.MustCompile(`[;&|\n]+`).Split(src, -1) {
			calls = append(calls, fromFields(strings.Fields(strings.NewReplacer(`"`, "", `'`, "").Replace(part))))
		}
		return calls, false
	}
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
			k := toCall(c, src)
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

func toCall(c *syntax.CallExpr, src string) call {
	var k call
	for _, a := range c.Assigns {
		k.env = append(k.env, assign(a))
	}
	for _, w := range c.Args {
		k.args = append(k.args, text(w))
		syntax.Walk(w, func(n syntax.Node) bool {
			if s, ok := n.(*syntax.CmdSubst); ok {
				k.sub = append(k.sub, src[s.Pos().Offset():s.End().Offset()])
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

var (
	wrappers = []string{"sudo", "env", "command", "exec", "nohup", "time", "nice", "timeout", "xargs", "trs", "rtk"}
	watched  = []string{"git", "docker", "pkill", "killall", "kill", "eval", "sh", "bash", "zsh", "dash", "ksh"}
)

// unwrap drops what only launches the real command: `env A=1 git ...`, `xargs git ...`.
func unwrap(k call) call {
	if len(k.args) == 0 || !slices.Contains(wrappers, path.Base(k.args[0])) {
		return k
	}
	for i, a := range k.args[1:] {
		if slices.Contains(watched, path.Base(a)) {
			if path.Base(k.args[0]) == "xargs" && path.Base(a) == "kill" {
				k.sub = append(k.sub, "xargs")
			}
			k.args = k.args[i+1:]
			return k
		}
		if strings.Contains(a, "=") {
			k.env = append(k.env, a)
		}
	}
	return k
}

func judge(c call) verdict {
	for _, e := range c.env {
		name, value, _ := strings.Cut(e, "=")
		if name == "LEFTHOOK" || name == "HUSKY" && value == "0" || strings.HasPrefix(name, "GIT_CONFIG_") && hookSetting(value) {
			return verdict{e + " turns the git hooks off", keepHooks}
		}
	}
	if len(c.args) == 0 {
		return verdict{}
	}
	switch args := c.args[1:]; path.Base(c.args[0]) {
	case "git":
		return git(args)
	case "docker":
		return docker(args)
	case "pkill", "killall":
		return verdict{path.Base(c.args[0]) + " stops processes by name", stopByPID}
	case "kill":
		if slices.ContainsFunc(c.sub, func(s string) bool { return regexp.MustCompile(`xargs|pgrep|pidof|lsof|\bps\b`).MatchString(s) }) {
			return verdict{"kill with a list of processes found by name or port", stopByPID}
		}
	}
	return verdict{}
}

const (
	keepHooks = "Let the hooks run and fix what they report. If a hook is wrong, say so; do not go around it."
	stopByPID = "Other sessions work on this machine: stop only the exact PID of a process you started."
)

func docker(args []string) verdict {
	has := func(names ...string) bool {
		return slices.ContainsFunc(args, func(a string) bool { return slices.Contains(names, a) })
	}
	filtered := slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "--filter") })
	switch {
	case has("prune") && !has("builder", "buildx") && !filtered:
		return verdict{"docker prune reaches every project on this machine", "Filter it: --filter label=project=<project>"}
	case has("compose") && has("down") && has("-v", "--volumes"):
		return verdict{"docker compose down -v deletes the volumes", "`docker compose stop` keeps the data."}
	}
	return verdict{}
}
