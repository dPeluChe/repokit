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

const steps = `
What to do:
  1. %s
  2. repokit run              every command has to pass here; fix the command, not the rule
     Too many old errors to fix now? The linter can fail on new ones only: ` + "`eslint --suppress-all`" + `
     once, or ` + "`golangci-lint run --new-from-merge-base=main`" + `. Do not leave the lint out
  3. repokit doctor --lint    proves that the lint sees every kind of code file
  4. repokit docs             links, paths and commands in the docs that are not there
  5. repokit orphans          files nobody uses; decide on each one with the person
  6. Commit .repokit.yml in a branch of its own and open a PR
If repokit or a skill got something wrong or could do better: repokit feedback [--skill <name>] "what happened, and what you expected"
`

// setup changes nothing: it is what an agent reads to write a good config.
func setup(root string) error {
	fmt.Print("repokit setup  read this, it changes nothing\n\n", always)
	if migrate.Wired(root) {
		fmt.Println("\nThis repo still has flowkit. `repokit clean` shows how it would move its checks to\n" +
			config.File + " and take the old files out; `repokit clean --apply` does it. Then go on at step 2.")
	}
	first := "repokit init              writes the file above; or write it by hand"
	cfg, err := config.Load(root, version)
	if err != nil {
		return err
	}
	known := cfg
	if cfg != nil {
		fmt.Printf("\nThis repo already has %s: %s\n", config.File, list(config.Names(cfg.Checks)))
		first = "Compare it with the commands the project has today"
	} else if found, source := migrate.Propose(root); source == "" {
		known = found
		fmt.Printf("\nNo known project here. Look for how it is checked (README, CI, scripts/) and write\n%s by hand.\n", config.File)
		first = "Write " + config.File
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
	fmt.Print(format)
	fmt.Printf(steps, first)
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
