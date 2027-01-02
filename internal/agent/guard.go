// Package agent stops a coding agent before it runs a destructive command or writes a secret.
package agent

import (
	"cmp"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"mvdan.cc/sh/v3/syntax"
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
// message or a heredoc is never taken for a command. It returns what stops it, or else what a
// person has to agree to: asked for a delete, let for a rule that REPOKIT_GUARD=off goes past.
func command(src, dir string, place Place) (blocked verdict, asked, let []verdict) {
	p := parser{place: place, state: nowhere(), broke: nowhere(), back: nowhere(), local: map[string]bool{}, running: map[*syntax.Stmt]bool{}}
	p.over, p.dirs = false, []string{cmp.Or(dir, unknown)}
	p.vars["HOME"], p.vars["TMPDIR"] = []string{place.Home}, []string{os.TempDir()}
	p.sent = []string{"HOME"}
	for _, name := range elsewhere {
		if _, ok := os.LookupEnv(name); ok {
			p.sent = append(p.sent, name)
		}
	}
	p.whole(src)
	if p.lost {
		asked = append(asked, verdict{What: "the command nests or repeats too much to read it all", Instead: "Split it into simpler commands.", Ask: true})
	}
	for _, c := range p.calls {
		if c.name() == "ln" {
			place.links = append(place.links, linked(c)...)
		}
		switch v := judge(c, place); {
		case v.What == "":
		case c.off:
			let = append(let, v)
		case v.Ask:
			asked = append(asked, v)
		default: // a yes to another part must not carry this one along
			return v, nil, nil
		}
	}
	return verdict{}, asked, let
}

func judge(c call, p Place) verdict {
	for _, e := range c.env {
		name, value, _ := strings.Cut(e, "=")
		if (name == "LEFTHOOK" || name == "HUSKY") && (value == "0" || value == "false") || strings.HasPrefix(name, "GIT_CONFIG_") && hookSetting(value) {
			return stop(e+" turns the git hooks off", keepHooks)
		}
	}
	if len(c.args) == 0 {
		return verdict{}
	}
	switch args := c.args[1:]; c.name() {
	case "git":
		v, writes := git(args)
		if writes && otherConfig(c.env, p.Home) {
			return stop("another git config leaves the hooks out", keepHooks)
		}
		return v
	case "repokit":
		if len(args) > 0 && args[0] == "uninstall" {
			return stop("repokit uninstall takes the hooks out of every repo", keepHooks)
		}
		return approves(args)
	case "rm":
		return p.remove(c)
	case "find":
		return p.find(c)
	case "gh":
		return gh(args)
	case "docker":
		return docker(args)
	case "docker-compose":
		return compose(args)
	case "pkill", "killall":
		return stop(path.Base(c.args[0])+" stops processes by name", stopByPID)
	case "kill":
		if len(args) > 1 && slices.ContainsFunc(args[1:], func(a string) bool { n, err := strconv.Atoi(a); return err == nil && n == -1 }) {
			return stop("kill with the PID -1 reaches every process of the user", stopByPID)
		}
		if !onlyAsks(c) && (c.found || slices.ContainsFunc(c.sub, finder.MatchString)) {
			return stop("kill with a list of processes found by name or port", stopByPID)
		}
	}
	return verdict{}
}

// otherConfig is true when git would read another global config; the last value counts.
func otherConfig(env []string, home string) bool {
	set := map[string]string{"HOME": home}
	for _, e := range env {
		if name, value, _ := strings.Cut(e, "="); slices.Contains(elsewhere, name) {
			set[name] = value
		}
	}
	return len(set) > 1 || strings.TrimRight(set["HOME"], "/") != strings.TrimRight(home, "/")
}

// approves are the commands of repokit that stand for the yes of a person.
func approves(args []string) verdict {
	has := func(names ...string) bool {
		return slices.ContainsFunc(args, func(a string) bool { a, _, _ = strings.Cut(a, "="); return slices.Contains(names, a) })
	}
	switch {
	case len(args) == 0 || has("--help", "-h"):
	case args[0] == "trust" && (!has("--repos") || has("--approve")):
		return verdict{What: "repokit trust approves the commands of a repo, and that is for a person who has read them", Instead: "Show the person the commands in .repokit.yml.", Ask: true}
	case args[0] == "clean" && has("--machine") && has("--apply"):
		return verdict{What: "repokit clean --machine --apply takes flowkit out of every repo of this machine", Instead: "Show the person what `repokit clean --machine` lists.", Ask: true}
	}
	return verdict{}
}

const (
	ownersBranch = "The owner decides that: ask, or let the PR merge do it. `repokit janitor` lists the ones whose PR is merged."

	keepHooks = "Let the hooks run and fix what they report. If a hook is wrong, say so; do not go around it."
	stopByPID = "Other sessions work on this machine: stop only the exact PID of a process you started."
)

// one target at most: any other word can be, or turn into, an option that changes the signal
var signalZero = regexp.MustCompile(`^(-0|-[sn] ?0)( ([^-\s]\S*)?)?$`)

// onlyAsks is true for signal 0, which tells if a process is there and does nothing to it. A
// word with several values can be another signal, unless it is a PID that only the shell knows.
func onlyAsks(kill call) bool {
	known := func(v string) bool { return plain(v) != "" && plain(v) != "_" }
	return signalZero.MatchString(strings.Join(kill.args[1:], " ")) &&
		!slices.ContainsFunc(kill.full, func(values []string) bool {
			return len(values) > 1 && slices.ContainsFunc(values, known)
		})
}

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
	filtered := slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(strings.TrimPrefix(a, "--filter="), "label=") })
	if args[0] == "image" && !slices.Contains(args, "-a") && !slices.Contains(args, "--all") { // only what no name points to
		filtered = filtered || slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(strings.TrimPrefix(a, "--filter="), "until=") })
	}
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

// gh catches what goes around the rules for git: the same loss through the API.
func gh(args []string) verdict {
	args = subcommand(args, "-R", "--repo")
	if len(args) < 2 {
		return verdict{}
	}
	switch sub := args[0] + " " + args[1]; {
	case sub == "repo delete":
		return stop("gh repo delete", "A person deletes a repo, on purpose.")
	case sub == "pr close" && slices.ContainsFunc(args[2:], func(a string) bool {
		return a == "--delete-branch" || a == "--delete-branch=true" || strings.HasPrefix(a, "-d")
	}):
		return stop("gh pr close --delete-branch deletes a branch that nobody merged", "Close it without that option. "+ownersBranch)
	case sub == "pr merge" && slices.ContainsFunc(args, func(a string) bool { return a == "--admin" || a == "--admin=true" }):
		return stop("gh pr merge --admin skips the checks and reviews of the branch", "Wait for them: `gh pr checks --watch`.")
	case sub == "api graphql" && slices.ContainsFunc(args, func(a string) bool { return strings.Contains(a, "deleteRef") }):
		return stop("gh api deletes a remote branch", ownersBranch)
	case args[0] == "api" && strings.EqualFold(option(args, "-X", "--method"), "DELETE"):
		for _, a := range args {
			a = strings.Trim(a, "/")
			if strings.Contains(a, "/git/refs/heads/") {
				return stop("gh api deletes a remote branch", ownersBranch)
			}
			if strings.HasPrefix(a, "repos/") && strings.Count(a, "/") == 2 {
				return stop("gh api deletes a whole repo", "A person deletes a repo, on purpose.")
			}
		}
	}
	return verdict{}
}

// option is the value of an option, in the next word or stuck to it.
func option(args []string, names ...string) string {
	for i, a := range args {
		for _, n := range names {
			if a == n && i+1 < len(args) {
				return args[i+1]
			}
			if v, ok := strings.CutPrefix(a, n); ok && v != "" {
				return strings.TrimPrefix(v, "=")
			}
		}
	}
	return ""
}
