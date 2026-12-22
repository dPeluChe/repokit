// Package agent stops a coding agent before it runs a destructive command or writes a secret.
package agent

import (
	"os"
	"path"
	"slices"
	"strings"
)

// Off is the way out a person can approve for one command.
const Off = "REPOKIT_GUARD=off"

// verdict is empty when the command may run.
type verdict struct {
	What, Instead string
	Ask           bool // a person can say yes to it: it is not always wrong
}

func stop(what, instead string) verdict { return verdict{What: what, Instead: instead} }

// command reads the shell command the way a shell does, so text inside quotes, a commit
// message or a heredoc is never taken for a command. off says it carries the way out.
func command(src, dir string, p Place) (v verdict, off bool) {
	pr := parser{vars: map[string][]string{"HOME": {p.Home}, "PWD": {"."}, "TMPDIR": {os.TempDir()}}}
	pr.parse(src)
	var outer []string
	for _, c := range pr.calls {
		switch {
		case c.opens:
			outer = append(outer, dir)
			continue
		case c.closes:
			dir, outer = outer[len(outer)-1], outer[:len(outer)-1]
			continue
		}
		if len(c.args) > 0 {
			switch path.Base(c.args[0]) {
			case "cd", "pushd":
				dir = p.cd(dir, c)
			case "rm":
				v = p.remove(dir, c)
			}
		}
		if v.What == "" {
			v = judge(c)
		}
		if v.What != "" {
			return v, pr.off
		}
	}
	return verdict{}, pr.off
}

func judge(c call) verdict {
	for _, e := range c.env {
		name, value, _ := strings.Cut(e, "=")
		if (name == "LEFTHOOK" || name == "HUSKY") && (value == "0" || value == "false") || strings.HasPrefix(name, "GIT_CONFIG_") && hookSetting(value) {
			return stop(e+" turns the git hooks off", keepHooks)
		}
	}
	if len(c.args) == 0 {
		return verdict{}
	}
	switch args := c.args[1:]; path.Base(c.args[0]) {
	case "git":
		v, writes := git(args)
		if writes && slices.ContainsFunc(c.env, func(e string) bool { return strings.HasPrefix(e, "GIT_CONFIG_GLOBAL=") }) {
			return stop("another global git config leaves the hooks out", keepHooks)
		}
		return v
	case "repokit":
		if len(args) > 0 && args[0] == "uninstall" {
			return stop("repokit uninstall takes the hooks out of every repo", keepHooks)
		}
	case "gh":
		return gh(args)
	case "docker":
		return docker(args)
	case "docker-compose":
		return compose(args)
	case "pkill", "killall":
		return stop(path.Base(c.args[0])+" stops processes by name", stopByPID)
	case "kill":
		if c.found || slices.ContainsFunc(c.sub, finder.MatchString) {
			return stop("kill with a list of processes found by name or port", stopByPID)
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
		return stop("docker prune reaches every project on this machine", "Filter it: --filter label=project=<project>")
	}
	return verdict{}
}

func compose(args []string) verdict {
	args = subcommand(args, "-f", "--file", "-p", "--project-name", "--profile", "--env-file", "--project-directory",
		"--progress", "--parallel", "--ansi")
	if len(args) > 0 && args[0] == "down" && (slices.Contains(args, "-v") || slices.Contains(args, "--volumes")) {
		return stop("docker compose down -v deletes the volumes", "`docker compose stop` keeps the data.")
	}
	return verdict{}
}
