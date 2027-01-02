package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/detect"
	"github.com/dPeluChe/repokit/internal/doctor"
	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/hooks"
	"github.com/dPeluChe/repokit/internal/migrate"
	"github.com/dPeluChe/repokit/internal/runner"
)

func initRepo(root string) error {
	if detect.Exists(root, config.File) {
		return fmt.Errorf("%s already exists: edit it, then `repokit run`", config.File)
	}
	cfg, source := migrate.Propose(root)
	if source == "" {
		return fmt.Errorf("no known project in this repo: write %s by hand. `repokit prompt` has the format", config.File)
	}
	text, err := migrate.Render(version, cfg)
	if err != nil {
		return err
	}
	if err := migrate.Write(root, text); err != nil {
		return err
	}
	fmt.Printf("Wrote %s from %s:\n\n%s\nThese come from the files here and nobody ran them yet: `repokit run`\n", config.File, source, text)
	if len(cfg.Push) == 0 && slices.ContainsFunc(cfg.Checks, func(c config.Check) bool { return c.Heavy }) {
		fmt.Println("note  a push runs no check: the ones here compile, and `repokit gate` runs them. To have one on push, name it in `push`")
	}
	if rule, is := migrate.Ignored(root); is {
		fmt.Printf("note  git ignores %s (%s): add `!%s` to .gitignore, or nobody else gets it\n", config.File, rule, config.File)
	}
	return hooks.Trust(root, cfg)
}

func load(root string) (*config.Config, error) {
	cfg, err := config.Load(root, version)
	if err == nil && cfg == nil {
		err = fmt.Errorf("this repo has no %s: `repokit prompt` explains how to write it", config.File)
	}
	return cfg, err
}

func runChecks(w io.Writer, root string, names []string, yes bool) error {
	cfg, err := load(root)
	if err != nil {
		return err
	}
	checks := []config.Check(cfg.Checks)
	if len(names) > 0 {
		checks = nil
		for _, n := range names {
			c, ok := cfg.Find(n)
			if !ok {
				return fmt.Errorf("%q is not in %s", n, config.File)
			}
			checks = append(checks, c)
		}
	}
	if len(checks) == 0 {
		return fmt.Errorf("%s has no checks", config.File)
	}
	if !hooks.MayRun(w, root, cfg, checks, yes, strings.TrimSpace("repokit run "+runner.Args(names))) {
		return hooks.ErrBlocked
	}
	_, passed := runner.Run(w, root, checks, cfg.Parallel, false)
	if why := hooks.Waiting(root, cfg); why != "" {
		fmt.Fprintln(w, "note trust ", why)
	}
	if !passed {
		return hooks.ErrBlocked
	}
	return nil
}

// statusJSON is `status` for a program.
type statusJSON struct {
	Version   string        `json:"version"`
	Hooks     bool          `json:"hooks"`   // registered on this machine
	Flowkit   bool          `json:"flowkit"` // still wired in this repo
	Config    bool          `json:"config"`
	Trusted   bool          `json:"trusted"`
	Checks    []checkStatus `json:"checks"`
	FileLines int           `json:"file_lines"`
	Off       []string      `json:"off"`
	hookCmd   string
	commit    []string
	push      []string
}

type checkStatus struct {
	Name    string `json:"name"`
	Command string `json:"command"`
	When    string `json:"when,omitempty"`
	Commit  bool   `json:"commit"`
	Push    bool   `json:"push"`
	Heavy   bool   `json:"heavy"`
}

func statusData(root string) (statusJSON, error) {
	cmd, hooked := hooks.Installed("pre-push")
	s := statusJSON{Version: version, Hooks: hooked, hookCmd: strings.TrimSuffix(cmd, " hook pre-push"), Flowkit: migrate.Wired(root), Checks: []checkStatus{}, Off: []string{}}
	cfg, err := config.Load(root, version)
	s.FileLines = cfg.FileLines()
	if err != nil || cfg == nil {
		return s, err
	}
	s.Config, s.Off = true, append(s.Off, cfg.Off...)
	s.commit, s.push = cfg.Commit, cfg.Push
	s.Trusted = len(cfg.Commit)+len(cfg.Push) == 0 || hooks.Trusted(root, cfg)
	for _, c := range cfg.Checks {
		s.Checks = append(s.Checks, checkStatus{c.Name, c.Cmd, c.When, slices.Contains(cfg.Commit, c.Name), slices.Contains(cfg.Push, c.Name), c.Heavy})
	}
	return s, nil
}

func status(root string, asJSON bool) error {
	s, err := statusData(root)
	if asJSON {
		if err != nil {
			return err
		}
		return printJSON(s)
	}
	fmt.Println("repokit ", s.Version)
	if s.Hooks {
		fmt.Println("hooks    registered:", s.hookCmd)
	} else {
		fmt.Println("hooks    NOT registered on this machine: `repokit install`")
	}
	if s.Flowkit {
		fmt.Println("flowkit  still here: `repokit clean`")
	}
	if err != nil {
		return err
	}
	if !s.Config {
		fmt.Printf("checks   none: this repo has no %s, only the rules run. Start with: `repokit prompt`\n", config.File)
		return nil
	}
	fmt.Printf("commit   %s\npush     %s\n", list(s.commit), list(s.push))
	if !slices.Contains(s.Off, "file-size") {
		fmt.Printf("limit    %d lines of code per file, comments and blank lines not counted\n", s.FileLines)
	}
	if len(s.Off) > 0 {
		fmt.Printf("off      %s\n", list(s.Off))
	}
	sayHeavy(root, s.Checks)
	if !s.Trusted {
		fmt.Println("trust    NO: nobody approved the commands, so " + hooks.Untrusted + ". Read them, then `repokit trust`")
	}
	return nil
}

// sayHeavy names the checks that build with every core and do not wait for their turn.
func sayHeavy(root string, checks []checkStatus) {
	var names []string
	for _, c := range checks {
		if !c.Heavy && detect.Heavy(root, c.Command) {
			names = append(names, c.Name)
		}
	}
	if len(names) > 0 {
		fmt.Printf("heavy    %s: it compiles and does not wait for its turn on this machine. Add `heavy: true`, with `min_version: 0.2.6`\n", list(names))
	}
}

func list(names []string) string {
	if len(names) == 0 {
		return "(no checks)"
	}
	return strings.Join(names, ", ")
}

func diagnose(lint, strict, yes bool) error {
	root, inRepo := gitx.Root(".")
	if lint {
		if inRepo != nil {
			return inRepo
		}
		if cfg, err := config.Load(root, version); err == nil && cfg != nil {
			lints := slices.DeleteFunc(slices.Clone([]config.Check(cfg.Checks)), func(c config.Check) bool { return !c.IsLint() && !c.IsTypes() })
			again := "repokit doctor --lint"
			if strict {
				again = "repokit doctor --strict"
			}
			if !hooks.MayRun(os.Stdout, root, cfg, lints, yes, again) {
				return hooks.ErrBlocked
			}
		}
		return doctor.Lint(os.Stdout, root, version, strict)
	}
	err := doctor.Machine(os.Stdout)
	if inRepo == nil {
		err = errors.Join(err, doctor.Repo(os.Stdout, root, version))
	}
	return err
}
