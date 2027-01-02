// Command repokit checks commits and pushes with the rules of each repo.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/dPeluChe/repokit/internal/feedback"
	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/hooks"
	"github.com/dPeluChe/repokit/internal/secrets"
	"github.com/dPeluChe/repokit/internal/update"
)

var version = "dev" // set by the release build

const usage = `repokit: the checks every repo needs, installed once per machine

This repo
  prompt [folder]  start here: the job for an agent, from what this repo has today: what to
                   write, how to prove it, what not to touch and what to report
  init             write .repokit.yml with the commands this repo already has
  run [check...]   run the checks now (all of them by default). In a clone whose commands nobody approved,
                   run, gate and doctor --lint show them and stop; --yes runs them this time
  gate [base]      review the whole branch: every rule and every check; for a PR and for CI
                   --rules leaves the checks out; --require-checks fails when the repo declares none;
                   --all reads the whole repo and not a branch, and blocks nothing; --json for a program
  turn -- <command>  run any command when no other heavy one is running on this machine: a build or a
                   test suite by hand, in a Makefile or in a script. Same output and exit code
  docs             links, commands and paths in the docs that are not there
  orphans [--all]  files nobody names, imports or loads, to decide what to do with each
  janitor [--all]  what this repo leaves on the machine: branches and worktrees, and which ones are already
                   in the main branch; its Docker, build folders and temporary folders of agents, with their
                   size. --apply deletes those branches and nothing else.
                   --repos [folder] has one line for each repo in it
  status           what is active here; --json for a program
  trust            let the hooks run this clone's commands
                   --repos [folder] shows the ones that wait in every repo up to 3 folders down (it follows no
                   links), in its worktrees and the branches not merged yet, to approve in one go
  size [lines]     files with more lines of code than the limit, or than this, in the whole repo
  doctor [--lint]  prove the hooks block; --lint proves the lint sees every kind of file, and
                   with --strict it also fails for the ones that are only helpers

This machine
  install [--agents]   register the git hooks for every repo; --agents also adds the
                       guard and the reminders to Claude Code and Codex
  uninstall            take both out
  update               get the latest version, and the hooks of the agents when it has new
                       ones (the version alone also comes once a day, on push)
  repos [folder]       which repos use repokit, flowkit or nothing

  skills [--update]    can every agent load its skills, and are their clones up to date? It asks the
                       remote of each clone; --update brings what is new
  feedback "text"      write down what repokit got wrong or could do better; it stays on
                       this machine. --skill <name> "text" does the same for a skill
                       feedback list [skill or repo] [--all], show <number>,
                       reply <number> "text", done <number> "how it ended"

Leaving flowkit
  clean [--apply]            this repo: shows the changes, makes them with --apply
  clean --machine [--apply]  the global hooks, once no repo needs them

Secrets, .env files and agent signatures are checked in every repo. Lint, types and
tests come from .repokit.yml: https://github.com/dPeluChe/repokit/blob/main/docs/GUIDES/CONFIG.md
has an example with every key.

Exit codes: 0 it passed or there is nothing to say, 1 something failed or was blocked, 2 only from the
guard of the agents: do not run that command.
`

// more is what a command needs to say and does not fit in usage.
var more = map[string]string{"gate": `
With no base it compares with the main branch of origin, or the local one. Uncommitted files count.

  ok       the rule looked and found nothing
  note     for a person to read; it does not fail
  BLOCKED  it fails: fix it, or write the exception in .repokit.yml
  skip     it did not look: nothing to review, or nothing changed in the files of that check

The last line is the result. PASS: the rules and the checks. RULES ONLY: the repo declares no check, so
nothing was built or tested. NOTHING REVIEWED: nothing differs from the base and no check ran; try
--all. FAIL is the only one that exits with 1.

  repokit gate origin/develop      against another branch
  repokit gate --rules             in a CI that runs the checks in its own steps
  repokit gate --all --json        what the repo already has, every line of it
`}

func main() {
	err := gitx.Plain()
	if err == nil {
		err = run(os.Args[1:])
	}
	if code := exitCode(0); errors.As(err, &code) {
		os.Exit(int(code))
	}
	if err != nil {
		if !errors.Is(err, hooks.ErrBlocked) {
			fmt.Fprintln(os.Stderr, "repokit:", err)
		}
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		fmt.Print(usage)
		return nil
	}
	cmd, args := args[0], args[1:]
	if i := slices.IndexFunc(args, func(a string) bool { return a == "--help" || a == "-h" }); i == 0 || i > 0 && cmd != "feedback" && cmd != "turn" { // there it is part of the text or of the command
		cmd, args = "help", []string{cmd}
	}
	flag := func(name string) bool {
		i := slices.Index(args, name)
		if i >= 0 {
			args = slices.Delete(args, i, i+1)
		}
		return i >= 0
	}
	switch cmd {
	case "help", "-h", "--help":
		text, err := helpFor(args)
		fmt.Print(text)
		return err
	case "version", "--version":
		fmt.Println(version)
		return nil
	case "agent":
		return agentHook()
	case "turn":
		return turn(args)
	case secrets.PassCommand:
		return secrets.RunPass(args)
	case "install":
		agents := flag("--agents")
		return noMore(args, func() error { return install(agents) })
	case "uninstall":
		return noMore(args, uninstall)
	case "update":
		background := flag(update.Background)
		return noMore(args, func() error { return selfUpdate(background) })
	case "repos":
		return repos(args)
	case "janitor":
		if flag("--repos") {
			all, dir := flag("--all"), "."
			if len(args) > 0 {
				dir, args = args[0], args[1:]
			}
			return noMore(args, func() error { return sweepRepos(dir, all) })
		}
	case "trust":
		if flag("--repos") {
			dir, code := ".", ""
			if i := slices.Index(args, "--approve"); i >= 0 {
				if i+1 == len(args) {
					return errors.New("--approve needs the code that `repokit trust --repos` prints")
				}
				code = args[i+1]
				args = slices.Delete(args, i, i+2)
			}
			if len(args) > 0 {
				dir, args = args[0], args[1:]
			}
			return noMore(args, func() error { return trustRepos(dir, code) })
		}
	case "skills":
		update := flag("--update")
		return noMore(args, func() error { return checkSkills(update) })
	case "feedback":
		return giveFeedback(args)
	case "clean":
		apply := flag("--apply")
		if flag("--machine") {
			return noMore(args, func() error { return cleanMachine(apply) })
		}
		return noMore(args, func() error { return cleanRepo(apply) })
	case "doctor":
		lint, strict, yes := flag("--lint"), flag("--strict"), flag("--yes")
		return noMore(args, func() error { return diagnose(lint || strict, strict, yes) })
	}
	folder := "."
	if cmd == "setup" { // its name until 0.2.1
		cmd = "prompt"
	}
	if cmd == "prompt" && len(args) > 0 {
		folder, args = args[0], args[1:]
	}
	root, err := gitx.Root(folder)
	if err != nil && cmd == "hook" {
		root, err = gitx.GitDir(".") // a push from a bare repo has no files, only commits to guard
	}
	if err != nil {
		return err
	}
	h := hooks.Hook{Root: root, Version: version, Out: os.Stderr}
	switch cmd {
	case "hook":
		if len(args) == 0 {
			return errors.New("missing hook name")
		}
		if args[0] == "commit-msg" {
			return hook(h, args) // it never blocks: nothing to remember on every commit
		}
		return remember(root, os.Stderr, "repokit hook "+args[0], func(w io.Writer) error { h.Out = w; return hook(h, args) })
	case "prompt":
		return noMore(args, func() error { return prompt(root) })
	case "docs":
		return noMore(args, func() error { return docs(root) })
	case "size":
		over := ""
		if len(args) > 0 {
			over, args = args[0], args[1:]
		}
		return noMore(args, func() error { return size(root, over) })
	case "orphans":
		all := flag("--all")
		return noMore(args, func() error { return orphans(root, all) })
	case "janitor":
		all, apply := flag("--all"), flag("--apply")
		return noMore(args, func() error { return sweep(root, all, apply) })
	case "init":
		return noMore(args, func() error { return initRepo(root) })
	case "trust":
		return noMore(args, func() error { return trust(root) })
	case "status":
		asJSON := flag("--json")
		return noMore(args, func() error { return status(root, asJSON) })
	case "run":
		yes := flag("--yes")
		return remember(root, os.Stdout, strings.Join(append([]string{"repokit run"}, args...), " "), func(w io.Writer) error { return runChecks(w, root, args, yes) })
	case "gate":
		rules, need, all, asJSON := flag("--rules"), flag("--require-checks"), flag("--all"), flag("--json")
		h.Yes = flag("--yes")
		if all && (rules || need || len(args) > 0) {
			return errors.New("--all reads the whole repo: it takes no base, no --rules and no --require-checks")
		}
		base := ""
		if len(args) > 0 {
			base, args = args[0], args[1:]
		}
		return noMore(args, func() error {
			out, said := io.Writer(os.Stdout), (*hooks.Report)(nil)
			if asJSON {
				out = io.Discard
			}
			review := func(w io.Writer) (err error) { h.Out = w; said, err = h.Gate(base, rules, need); return err }
			if all { // it blocks nothing, and says nothing about what the gate blocked before
				review = func(w io.Writer) (err error) { h.Out = w; said, err = h.Audit(); return err }
			}
			name := "repokit gate"
			if all {
				name += " --all"
			}
			err := remember(root, out, name, review)
			if asJSON && (err == nil || errors.Is(err, hooks.ErrBlocked)) {
				return errors.Join(printJSON(said), err)
			}
			return err
		})
	}
	return fmt.Errorf("unknown command %q, see `repokit help`", cmd)
}

// helpFor is the part of usage about one command, or all of it.
func helpFor(args []string) (string, error) {
	if len(args) == 0 || slices.Contains([]string{"help", "-h", "--help", "version", "--version", "setup", "hook", "agent"}, args[0]) {
		return usage, nil
	}
	part := regexp.MustCompile("(?m)^  "+regexp.QuoteMeta(args[0])+" .*\n(?:   .*\n)*").FindAllString(usage, -1)
	if len(part) == 0 {
		return "", fmt.Errorf("unknown command %q, see `repokit help`", args[0])
	}
	return "repokit " + args[0] + "\n\n" + strings.Join(part, "") + more[args[0]] + "\nEvery command: `repokit help`\n", nil
}

func printJSON(v any) error {
	e := json.NewEncoder(os.Stdout)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	return e.Encode(v)
}

// remember keeps what was blocked, for a `repokit feedback` that comes right after.
func remember(root string, out io.Writer, name string, do func(io.Writer) error) error {
	var text bytes.Buffer
	err := do(io.MultiWriter(out, &text))
	if errors.Is(err, hooks.ErrBlocked) {
		feedback.Remember(root, name, text.String())
	} else if err == nil {
		feedback.Forget(root, name)
	}
	return err
}

// noMore refuses arguments nobody reads: a typo must not look like a success.
func noMore(args []string, do func() error) error {
	if len(args) > 0 {
		return fmt.Errorf("unexpected %q, see `repokit help`", args[0])
	}
	return do()
}

func hook(h hooks.Hook, args []string) error {
	switch {
	case args[0] == "pre-commit":
		return h.PreCommit()
	case args[0] == "commit-msg" && len(args) > 1:
		return h.CommitMsg(args[1])
	case args[0] == "pre-push":
		in, err := io.ReadAll(os.Stdin)
		if err != nil {
			return err
		}
		args = append(args, "", "") // the remote's name and URL, which only git gives
		defer update.InBackground(version)
		return h.PrePush(args[2], string(in))
	}
	return fmt.Errorf("unknown hook %q", args[0])
}
