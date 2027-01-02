package main

import (
	"fmt"
	"slices"
	"strings"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/detect"
	"github.com/dPeluChe/repokit/internal/migrate"
)

const always = `Already on in every repo, with nothing to configure:
  commit  blocks secrets and .env files, takes the agent signature out of the message
  push    looks for secrets again in every commit that goes out
`

const format = `
The format. Everything is optional, and an unknown key is an error:
  checks:                    # the commands of this project, by name
    lint: npm run lint
    test:
      run: npm test
      when: src/**           # on commit and push, only if one of these files changed
    build:
      run: make build
      heavy: true            # it compiles: one at a time on this machine, in any repo or session
  commit: [lint]             # keep it to a few seconds
  push: [lint]               # without this line: the checks named lint and typecheck
  limits: {file_lines: 500}
  off: [docs]                # rules to leave out
  keep: [public/press/**]    # files something outside the repo loads, for ` + "`repokit orphans`" + `
  min_version: 0.2.6         # needed with ` + "`heavy`" + ` and ` + "`keep`" + `
Tests and builds usually stay out of commit and push: ` + "`repokit gate`" + ` runs every check
before a PR. A build started by hand, or by a Makefile, waits in the same line with
` + "`repokit turn -- <command>`" + `.
`

const limits = `
Limits of this job:
  - Work in a branch of its own, from the main branch. If there is uncommitted work, stop and ask
  - Change only .repokit.yml, what ` + "`repokit clean`" + ` takes out or tells you to (a script that needs
    flowkit is part of this job) and, if step 2 needs it, the list of old lint errors. The errors themselves, docs and unused files: list them, do not fix them here
  - When a hook blocks, fix the cause or stop and ask. Never go around it
  - Open the PR and leave the merge to the person
`

const steps = `
What to do:
  1. %s
  2. repokit run --yes        every command has to pass here; fix the command, not the rule
     Too many old errors to fix now? The linter can fail on new ones only. Do not leave the lint out:
       ESLint 9.24 or later   ` + "`npx eslint . --suppress-all`" + ` once; commit the eslint-suppressions.json it writes
       golangci-lint          ` + "`--new-from-merge-base=<main branch>`" + ` in the command
       Another linter         stop and ask the person
     Did you write or change a command by hand? A push stops until ` + "`repokit trust`" + `.
     For the commands you wrote in this job, show them and run it: the person gets a question, or you are told to ask them.
     If somebody else changed them, ask the person first
  3. repokit doctor --lint    proves that the lint sees the JS, TS, Python, Go, Swift and shell files
  4. repokit docs             links, paths and commands in the docs that are not there
  5. repokit orphans          files nobody uses, for the person to decide
  6. repokit janitor          what this repo leaves on the machine: merged branches, Docker, build folders, temporary folders
     of agents. Only read it: do not run --apply nor the commands it prints
  7. %s

Then tell the person, in their language:
  - The PR, which checks run on commit, on push and in the gate, and how long the push took
  - What failed, and if it already failed before this job
  - What repokit blocked by mistake, let through or did not run: the command and its exact output
  - From steps 3 to 5, how many findings there are and the ones that deserve a task
  - From step 6, how much space it takes and what could go first. Keep it out of the PR: it can name other projects
  - What was confusing or slow
Save each one that is about repokit or a skill, without secrets, so that its repo gets it:
  repokit feedback [--skill <name>] "what happened, and what you expected"
`

// prompt changes nothing: it is the whole job, for an agent that has not seen repokit before.
func prompt(root string) error {
	cfg, err := config.Load(root, version)
	if err != nil {
		return err
	}
	flowkit, _, err := migrate.Repo(root, version) // what `repokit clean` would do
	if err != nil {
		return err
	}
	known, source := cfg, ""
	if cfg == nil {
		known, source = migrate.Propose(root)
	}
	goal, last := "give this repo a "+config.File+" whose checks pass", "Commit, `repokit gate`, push and open the PR"
	var found, first string
	switch {
	case cfg != nil:
		goal = "check that what repokit runs in this repo is still right"
		found = "This repo already has " + config.File + ": " + list(config.Names(cfg.Checks)) + "\n"
		first = "Compare " + config.File + " with the commands the project has today"
		last = "If a file changed: commit, `repokit gate`, push and open the PR"
	case source == "":
		found = "No known project here. Look for how it is checked (README, CI, scripts/).\n"
		first = "Write " + config.File + " by hand"
	default:
		text, err := migrate.Render(version, known)
		if err != nil {
			return err
		}
		found = "Found here, from " + source + ":\n\n" + indent(text)
		first = "repokit init              writes the file above; or write it by hand"
	}
	if len(flowkit) > 0 {
		goal = "move this repo from flowkit to repokit"
		if source != "" {
			first = "repokit clean             shows how it writes the file above and takes flowkit out;\n     `repokit clean --apply` does it"
		} else {
			first += ". Then `repokit clean` shows\n     how it takes flowkit out, and `repokit clean --apply` does it"
		}
	}
	fmt.Printf("repokit prompt  this is the job; reading it changes nothing\n\nRepo: %s\nGoal: %s, and tell the person how it went\n\n%s\n%s", root, goal, always, found)
	if len(known.Only) > 0 && len(known.Checks) == 0 {
		fmt.Println("\nThis root only holds other repos, so it needs no checks: skip steps 2 and 3, and in step 6 run `repokit janitor --repos`, which reads all of them")
	}
	if len(known.Checks) > 0 && !slices.ContainsFunc(known.Checks, config.Check.IsLint) {
		fmt.Println("\nNo linter found. Look in the README, CI and scripts/. If there is none, skip step 3 and tell the person: adding one is another job")
	}
	if others := unlisted(root, known); len(others) > 0 {
		fmt.Printf("\nOther projects in folders, without a check: %s\n", list(others))
		fmt.Println("Add theirs as `cd <folder> && <command>`, with `when: <folder>/**`")
	}
	fmt.Print(format, limits)
	fmt.Printf(steps, first, last)
	return nil
}

// unlisted are the projects in folders that no check mentions.
func unlisted(root string, cfg *config.Config) []string {
	return slices.DeleteFunc(detect.Projects(root), func(dir string) bool {
		return detect.Member(root, dir) || slices.ContainsFunc(cfg.Checks, func(c config.Check) bool { return detect.Reaches(root, c.Cmd, dir) })
	})
}

func indent(text string) string {
	return "  " + strings.ReplaceAll(strings.TrimRight(text, "\n"), "\n", "\n  ") + "\n"
}
