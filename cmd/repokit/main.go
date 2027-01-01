// Command repokit checks commits and pushes with the rules of each repo.
package main

import (
	"bytes"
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
  run [check...]   run the checks now (all of them by default)
  gate [base]      review the whole branch: every rule and every check; for a PR and for CI
                   --rules leaves the checks out; --require-checks fails when the repo declares none
  docs             links, commands and paths in the docs that are not there
  orphans [--all]  files nobody names, imports or loads, to decide what to do with each
  janitor [--all]  local branches and extra worktrees: which ones are already in the main branch,
                   which ones could lose work. --apply deletes the first branches
  status           what is active here
  trust            let the hooks run this clone's commands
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

  skills [--update]    can every agent load its skills, and are their clones up to date?
  feedback "text"      write down what repokit got wrong or could do better; it stays on
                       this machine. --skill <name> "text" does the same for a skill
                       feedback list [skill or repo] [--all], show <number>,
                       reply <number> "text", done <number> "how it ended"

Leaving flowkit
  clean [--apply]            this repo: shows the changes, makes them with --apply
  clean --machine [--apply]  the global hooks, once no repo needs them

Secrets, .env files and agent signatures are checked in every repo. Lint, types and
tests come from .repokit.yml.
`

func main() {
	err := gitx.Plain()
	if err == nil {
		err = run(os.Args[1:])
	}
	if errors.Is(err, errGuard) {
		os.Exit(2) // the code Claude Code and Codex read as "do not run it"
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
	if slices.Contains(args, "--help") || slices.Contains(args, "-h") {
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
		fmt.Print(helpFor(args))
		return nil
	case "version", "--version":
		fmt.Println(version)
		return nil
	case "agent":
		return agentHook()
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
		lint, strict := flag("--lint"), flag("--strict")
		return noMore(args, func() error { return diagnose(lint || strict, strict) })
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
		return noMore(args, func() error { return clearBranches(root, all, apply) })
	case "init":
		return noMore(args, func() error { return initRepo(root) })
	case "trust":
		return noMore(args, func() error { return trust(root) })
	case "status":
		return noMore(args, func() error { return status(root) })
	case "run":
		return remember(root, os.Stdout, strings.Join(append([]string{"repokit run"}, args...), " "), func(w io.Writer) error { return runChecks(w, root, args) })
	case "gate":
		rules, need := flag("--rules"), flag("--require-checks")
		base := ""
		if len(args) > 0 {
			base, args = args[0], args[1:]
		}
		return noMore(args, func() error {
			return remember(root, os.Stdout, "repokit gate", func(w io.Writer) error { h.Out = w; return h.Gate(base, rules, need) })
		})
	}
	return fmt.Errorf("unknown command %q, see `repokit help`", cmd)
}

// helpFor is the part of usage about one command, or all of it.
func helpFor(args []string) string {
	if len(args) > 0 {
		part := regexp.MustCompile("(?m)^  "+regexp.QuoteMeta(args[0])+" .*\n(?:   .*\n)*").FindAllString(usage, -1)
		if len(part) > 0 {
			return "repokit " + args[0] + "\n\n" + strings.Join(part, "") + "\nEvery command: `repokit help`\n"
		}
	}
	return usage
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
