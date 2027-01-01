package main

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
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
	if call.Event == "" || call.Event == "PreToolUse" {
		stop, question, err := call.Guard(os.Stderr, agent.Scanner{Secret: secrets.Text, IsEnv: envFile}, agent.PlaceOf(call))
		if err != nil {
			return err
		}
		if stop {
			return errGuard
		}
		if question != "" {
			return call.Ask(os.Stdout, question)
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
		return call.Answer(os.Stdout, s.Touch(call.Folders()))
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
	root := gitx.Top(filepath.Dir(file))
	if root == "" {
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
	return eachAgent(gitx.Quote(bin), false)
}

func uninstall() error {
	if err := hooks.Uninstall(); err != nil {
		return err
	}
	fmt.Println("git hooks   removed")
	return eachAgent("", false)
}

func eachAgent(bin string, onlyBehind bool) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	files := agent.Agents(home)
	for _, f := range slices.Sorted(maps.Keys(files)) {
		if onlyBehind && !agent.Behind(f) {
			continue
		}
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

// selfUpdate also brings the hooks of the agents up to date, but only when a person runs it:
// Codex skips a hook that changed until it is approved, and nobody would see that.
func selfUpdate(background bool) error {
	latest, err := update.Latest()
	if err != nil {
		return err
	}
	if latest == version {
		fmt.Println("repokit", version, "is the latest")
		if background {
			return nil
		}
		return refreshAgents()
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
	if background {
		return nil
	}
	next := exec.Command(bin, "update") // the new version knows its own hooks
	next.Stdout, next.Stderr = os.Stdout, os.Stderr
	return next.Run()
}

func refreshAgents() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(slices.Collect(maps.Keys(agent.Agents(home))), agent.Behind) {
		return nil
	}
	bin, err := hooks.Install()
	if err != nil {
		return err
	}
	return eachAgent(gitx.Quote(bin), true) // one whose guard a person took out stays out
}

func repos(args []string) error {
	dir := "."
	if len(args) > 0 {
		dir, args = args[0], args[1:]
	}
	return noMore(args, func() error {
		count := map[string]int{}
		for _, r := range gitx.Below(dir, repoDepth) {
			state := migrate.State(r)
			count[state]++
			if state != "none" {
				fmt.Printf("%-8s %s\n", state, r)
			}
		}
		fmt.Printf("\n%d repokit, %d flowkit, %d with both, %d with neither (their secrets are still checked), looking %d folders down\n",
			count["repokit"], count["flowkit"], count["both"], count["none"], repoDepth)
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
	nothing := "this repo has nothing from flowkit"
	if len(notes) > 0 {
		nothing = "flowkit's hooks are not in this repo"
	}
	if err := do(steps, notes, apply, nothing); err != nil || !apply || len(steps) == 0 {
		return err
	}
	if cfg, err := config.Load(root, version); err != nil {
		return err
	} else if fresh && cfg != nil {
		if err := hooks.Trust(root, cfg); err != nil {
			return err
		}
	}
	fmt.Println("\nNow: `repokit run`, then commit it in a branch of its own. If you change a command in " + config.File + ": `repokit trust`")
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
