package agent

import (
	"slices"
	"strings"
)

func hookSetting(s string) bool {
	s = strings.ToLower(s)
	return strings.Contains(s, "core.hookspath") || strings.HasPrefix(s, "hook.")
}

// flags splits arguments the way git does: long options, the letters of short clusters
// and the rest. Letters in takesValue swallow what follows them; letters in attached only
// what is in the same word.
func flags(args []string, takesValue, attached string) (long []string, short string, rest []string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			return long, short, append(rest, args[i+1:]...)
		case strings.HasPrefix(a, "--"):
			long = append(long, a)
			if slices.Contains(longValues, a) {
				i++
			}
		case len(a) > 1 && a[0] == '-':
			for j, r := range a[1:] {
				if strings.ContainsRune(attached, r) {
					break
				}
				if strings.ContainsRune(takesValue, r) {
					if j == len(a)-2 {
						i++
					}
					break
				}
				short += string(r)
			}
		default:
			rest = append(rest, a)
		}
	}
	return long, short, rest
}

var (
	longValues = []string{"--message", "--file", "--author", "--date", "--trailer", "--grep", "--template",
		"--reuse-message", "--reedit-message", "--fixup", "--squash", "--cleanup"}
	// the commands that run hooks, so the ones where --no-verify means something
	runHooks = []string{"commit", "push", "merge", "pull", "rebase", "am", "cherry-pick", "revert"}
)

// git also says whether the command writes commits or sends them.
func git(args []string) (v verdict, writes bool) {
	args, v = globalOptions(args)
	if v.What != "" || len(args) == 0 {
		return v, false
	}
	return gitSub(args[0], args[1:]), slices.Contains(runHooks, args[0])
}

func globalOptions(args []string) ([]string, verdict) {
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		switch a := args[0]; {
		case a == "-c" || a == "--config-env":
			if len(args) > 1 && hookSetting(args[1]) {
				return nil, verdict{"git -c " + args[1] + " turns the hooks off", keepHooks}
			}
			args = args[1:]
		case a == "-C" || a == "--git-dir" || a == "--work-tree" || a == "--namespace":
			args = args[1:]
		case strings.HasPrefix(a, "-c") && hookSetting(a[2:]):
			return nil, verdict{"git " + a + " turns the hooks off", keepHooks}
		}
		if len(args) > 0 {
			args = args[1:]
		}
	}
	return args, verdict{}
}

func gitSub(sub string, args []string) verdict {
	values := map[string]string{"commit": "mFCct", "push": "o", "branch": "u", "checkout": "bB", "switch": "cC", "clean": "e", "log": "SGLn", "grep": "efABCm"}
	attached := map[string]string{"commit": "uS"}
	long, short, rest := flags(args, values[sub], attached[sub])
	is := func(name string) bool { // git accepts a long option cut short: --forc, --no-veri
		return slices.ContainsFunc(long, func(l string) bool {
			l, _, _ = strings.Cut(l, "=")
			return l == name || len(l) > 6 && strings.HasPrefix(name, l)
		})
	}
	has := func(letter string) bool { return strings.Contains(short, letter) }

	if slices.Contains(runHooks, sub) && is("--no-verify") || sub == "commit" && has("n") {
		return verdict{"git " + sub + " without the hooks", keepHooks}
	}
	switch sub {
	case "config":
		return gitConfig(long, rest)
	case "push":
		switch {
		case slices.Contains(long, "--force") || has("f") || slices.Contains(long, "--mirror"):
			return verdict{"git push --force", "Use --force-with-lease if the remote branch really needs a rewrite."}
		case slices.ContainsFunc(rest, func(r string) bool { return strings.HasPrefix(r, "+") }):
			return verdict{"git push +branch forces it", "Use --force-with-lease if the remote branch really needs a rewrite."}
		case is("--delete") || has("d") || slices.ContainsFunc(rest, func(r string) bool { return strings.HasPrefix(r, ":") && r != ":" }):
			return verdict{"git push deletes a remote branch", "The owner decides that: ask, or let the PR merge do it."}
		}
	case "reset":
		if is("--hard") {
			return verdict{"git reset --hard loses uncommitted work", "Use `git stash`, or `git restore <file>` on what you mean to discard."}
		}
	case "clean":
		if (is("--force") || has("f")) && !is("--dry-run") && !has("n") {
			return verdict{"git clean -f deletes files git does not have", "List them first with `git clean -n`."}
		}
	case "branch":
		if has("D") || (is("--delete") || has("d")) && (is("--force") || has("f")) {
			return verdict{"git branch -D drops commits nobody merged", "`git branch -d` refuses when there is work to lose."}
		}
	case "filter-branch", "filter-repo":
		return verdict{"git " + sub + " rewrites the history", "A person runs this on purpose."}
	case "stash":
		if len(rest) > 0 && (rest[0] == "drop" || rest[0] == "clear") {
			return verdict{"git stash " + rest[0] + " loses saved work", "Look at it first: `git stash list`, `git stash show`."}
		}
	case "checkout", "switch", "restore":
		if sub != "restore" && (is("--force") || has("f") || is("--discard-changes")) {
			return verdict{"git " + sub + " --force throws away local changes", "Commit or stash them first."}
		}
		unstageOnly := sub == "restore" && (is("--staged") || has("S")) && !is("--worktree") && !has("W")
		if !unstageOnly && slices.ContainsFunc(rest, func(r string) bool { return r == "." || r == ":/" }) {
			return verdict{"git " + sub + " . throws away every local change", "Name the files: `git restore <file>`."}
		}
	case "worktree":
		if len(rest) > 0 && rest[0] == "remove" && (is("--force") || has("f")) {
			return verdict{"git worktree remove --force loses uncommitted work", "Remove it without --force, or commit first."}
		}
	case "update-ref":
		if has("d") || is("--delete") {
			return verdict{"git update-ref -d deletes a branch by hand", "A person runs this on purpose."}
		}
	}
	return verdict{}
}

func gitConfig(long, rest []string) verdict {
	removes := slices.ContainsFunc(long, func(l string) bool { return strings.HasPrefix(l, "--unset") || l == "--remove-section" })
	if len(rest) > 0 {
		switch rest[0] {
		case "unset", "remove-section":
			removes, rest = true, rest[1:]
		case "get", "list":
			return verdict{}
		case "set":
			rest = rest[1:]
		}
	}
	if len(rest) == 0 || !hookSetting(rest[0]) {
		return verdict{}
	}
	if removes || len(rest) > 1 || strings.Contains(rest[0], "=") {
		return verdict{"git config " + rest[0] + " changes which hooks run", keepHooks}
	}
	return verdict{}
}
