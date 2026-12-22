package main

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/dPeluChe/repokit/internal/agent"
	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/detect"
	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/hooks"
	"github.com/dPeluChe/repokit/internal/migrate"
	"github.com/dPeluChe/repokit/internal/secrets"
	"github.com/dPeluChe/repokit/internal/session"
	"github.com/dPeluChe/repokit/internal/update"
)

var errGuard = errors.New("stopped by the guard")

// agentHook answers Claude Code and Codex: one command for every event.
func agentHook() error {
	call, err := agent.Read(os.Stdin)
	if err != nil {
		return err
	}
	if tool := call.Event == "" || call.Event == "PreToolUse"; tool {
		if stop, err := call.Guard(os.Stderr, agent.Scanner{Secret: secrets.Text, IsEnv: envFile}); err != nil {
			return err
		} else if stop {
			return errGuard
		}
	}
	s, err := session.Open(call.Session, version)
	if err != nil {
		return nil // a reminder is never worth an error in the middle of the work
	}
	switch call.Event {
	case "SessionStart":
		return call.Answer(os.Stdout, s.Start(call.Dir, call.Source == "startup"))
	case "PreToolUse":
		return call.Answer(os.Stdout, s.Touch(call.Paths()))
	case "PostToolUse":
		s.Ran(call.Command(), call.Dir)
	case "Stop":
		if !call.Waiting() {
			return call.Answer(os.Stdout, s.End(call.Again))
		}
	}
	return nil
}

// envFile follows the repo that holds the file: it can have the rule off.
func envFile(file string) bool {
	if !hooks.IsEnv(file) {
		return false
	}
	dir := filepath.Dir(file)
	for !detect.Exists(dir, ".") && dir != filepath.Dir(dir) {
		dir = filepath.Dir(dir)
	}
	root, err := gitx.Root(dir)
	if err != nil {
		return true
	}
	cfg, err := config.Load(root, version)
	return err != nil || cfg.Enabled("env-files")
}

func install(agents bool) error {
	bin, err := hooks.Install()
	if err != nil {
		return err
	}
	fmt.Println("git hooks   registered for every repo, using", bin)
	if !agents {
		return nil
	}
	return eachAgent(gitx.Quote(bin))
}

func uninstall() error {
	if err := hooks.Uninstall(); err != nil {
		return err
	}
	fmt.Println("git hooks   removed")
	return eachAgent("")
}

func eachAgent(bin string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	files := agent.Agents(home)
	for _, f := range slices.Sorted(maps.Keys(files)) {
		here, err := agent.Install(f, files[f], bin)
		if err != nil {
			return err
		}
		switch {
		case !here:
			fmt.Println("agent guard skipped, no such agent here:", f)
		case bin == "":
			fmt.Println("agent guard removed from", f)
		default:
			fmt.Println("agent guard in", f)
		}
	}
	if bin != "" {
		fmt.Println("Codex skips a new hook until you approve it once with /hooks")
	}
	return nil
}

func selfUpdate() error {
	latest, err := update.Latest()
	if err != nil {
		return err
	}
	if latest == version {
		fmt.Println("repokit", version, "is the latest")
		return nil
	}
	bin, err := os.Executable()
	if err != nil {
		return err
	}
	if bin, err = filepath.EvalSymlinks(bin); err != nil {
		return err
	}
	if err := update.Apply(bin, latest); err != nil {
		return err
	}
	fmt.Printf("repokit %s -> %s\n", version, latest)
	return nil
}

func repos(args []string) error {
	dir := "."
	if len(args) > 0 {
		dir, args = args[0], args[1:]
	}
	return noMore(args, func() error {
		count := map[string]int{}
		for _, r := range migrate.Repos(dir) {
			state := migrate.State(r)
			count[state]++
			if state != "none" {
				fmt.Printf("%-8s %s\n", state, r)
			}
		}
		fmt.Printf("\n%d repokit, %d flowkit, %d with both, %d with neither (their secrets are still checked)\n",
			count["repokit"], count["flowkit"], count["both"], count["none"])
		return nil
	})
}

func cleanRepo(apply bool) error {
	root, err := gitx.Root(".")
	if err != nil {
		return err
	}
	steps, notes, err := migrate.Repo(root, version)
	if err != nil {
		return err
	}
	fresh := !detect.Exists(root, config.File)
	if err := do(steps, notes, apply, "this repo has nothing from flowkit"); err != nil || !apply || len(steps) == 0 {
		return err
	}
	if cfg, err := config.Load(root, version); err != nil {
		return err
	} else if fresh && cfg != nil {
		if err := hooks.Trust(root, cfg); err != nil {
			return err
		}
	}
	fmt.Println("\nNow: `repokit run`, then commit it in a branch of its own")
	return nil
}

func cleanMachine(apply bool) error {
	if _, ok := hooks.Installed("pre-commit"); !ok {
		return errors.New("run `repokit install` first: this would leave every repo without hooks")
	}
	steps, notes, err := migrate.Machine()
	if err != nil {
		return err
	}
	return do(steps, notes, apply, "no flowkit hooks on this machine")
}

func do(steps []migrate.Step, notes []string, apply bool, nothing string) error {
	if len(steps) == 0 {
		fmt.Println(nothing)
	}
	for _, s := range steps {
		if apply {
			if err := s.Do(); err != nil {
				return fmt.Errorf("%s: %w", s.Text, err)
			}
			fmt.Print("done  ")
		} else {
			fmt.Print("would ")
		}
		fmt.Println(s.Text)
	}
	for _, n := range notes {
		fmt.Println("note ", n)
	}
	if !apply && len(steps) > 0 {
		fmt.Println("\nNothing changed. Add --apply to do it")
	}
	return nil
}
