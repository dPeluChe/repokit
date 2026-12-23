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
  commit: [lint]             # keep it to a few seconds
  push: [lint, typecheck]    # without this line: the checks with those two names
  limits: {file_lines: 500}
  off: [docs]                # rules to leave out
  keep: [public/press/**]    # files something outside the repo loads, for ` + "`repokit orphans`" + `
  min_version: 0.2.0         # needed with ` + "`keep`" + `
Tests and builds usually stay out of commit and push: ` + "`repokit gate`" + ` runs every check
before a PR.
`

const limits = `
Limits of this job:
  - Work in a branch of its own, from the main branch. If there is uncommitted work, stop and ask
  - Change only .repokit.yml and what ` + "`repokit clean`" + ` takes out. Lint errors, docs and unused files:
    list them, do not fix them here
  - When a hook blocks, fix the cause or stop and ask. Never go around it
  - Open the PR and leave the merge to the person
`

const steps = `
What to do:
  1. %s
  2. repokit run              every command has to pass here; fix the command, not the rule
     Too many old errors to fix now? The linter can fail on new ones only: ` + "`eslint --suppress-all`" + `
     once, or ` + "`golangci-lint run --new-from-merge-base=main`" + `. Do not leave the lint out
  3. repokit doctor --lint    proves that the lint sees every kind of code file
  4. repokit docs             links, paths and commands in the docs that are not there
  5. repokit orphans          files nobody uses, for the person to decide
  6. %s

Then tell the person, in their language:
  - The PR, which checks run on commit, on push and in the gate, and how long the push took
  - What failed, and if it already failed before this job
  - What repokit blocked by mistake, let through or did not run: the command and its exact output
  - From steps 3 to 5, how many findings there are and the ones that deserve a task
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
	wired := migrate.Wired(root)
	goal, first, last := "give this repo a "+config.File+" whose checks pass", "repokit init              writes the file above; or write it by hand",
		"Commit, `repokit gate`, push and open the PR"
	switch {
	case wired:
		goal = "move this repo from flowkit to repokit"
		first = "repokit clean             shows how it moves the checks to " + config.File + " and takes the old\n" +
			"     files out; `repokit clean --apply` does it"
	case cfg != nil:
		goal = "check that what repokit runs in this repo is still right"
		first = "Compare " + config.File + " with the commands the project has today"
		last = "If the file changed: commit, `repokit gate`, push and open the PR"
	}
	fmt.Printf("repokit prompt  this is the job; reading it changes nothing\n\nRepo: %s\nGoal: %s, and tell the person how it went\n\n%s", root, goal, always)
	known := cfg
	if cfg != nil {
		fmt.Printf("\nThis repo already has %s: %s\n", config.File, list(config.Names(cfg.Checks)))
	} else if found, source := migrate.Propose(root); source == "" {
		known = found
		fmt.Printf("\nNo known project here. Look for how it is checked (README, CI, scripts/) and write\n%s by hand.\n", config.File)
		if !wired {
			first = "Write " + config.File
		}
	} else {
		known = found
		text, err := migrate.Render(version, found)
		if err != nil {
			return err
		}
		fmt.Printf("\nFound here, from %s:\n\n%s", source, indent(text))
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
		return detect.Member(root, dir) || slices.ContainsFunc(cfg.Checks, func(c config.Check) bool { return strings.Contains(c.Cmd, dir) })
	})
}

func indent(text string) string {
	return "  " + strings.ReplaceAll(strings.TrimRight(text, "\n"), "\n", "\n  ") + "\n"
}
