package hooks

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/rules"
	"github.com/dPeluChe/repokit/internal/runner"
	"github.com/dPeluChe/repokit/internal/secrets"
)

// Judge splits findings into the ones that block, the reasoned ones a reviewer should
// read, and how many a dated exception covers.
func Judge(cfg *config.Config, found []rules.Lowered) (strict, reasoned []string, allowed int) {
	today := time.Now().Format(time.DateOnly)
	for _, f := range found {
		switch {
		case f.Kind == rules.Reasoned:
			reasoned = append(reasoned, f.String())
		case cfg.Allowed(f.Kind, f.File, today):
			allowed++
		default:
			strict = append(strict, f.String())
		}
	}
	return strict, reasoned, allowed
}

// Gate is the whole review of a branch: every rule on what it changes, then every check.
// It runs the same in a terminal and in CI, and one run shows every problem.
func (h Hook) Gate(base string, rulesOnly bool) error {
	cfg, err := config.Load(h.Root, h.Version)
	if err != nil {
		return err
	}
	if base == "" {
		if base = gitx.DefaultBranch(h.Root); base == "" {
			return errors.New("no main branch to compare with: `repokit gate <base>`")
		}
	}
	fork, err := gitx.Run(h.Root, "merge-base", base, "HEAD")
	if err != nil {
		return fmt.Errorf("cannot compare with %s (in CI, check out with fetch-depth: 0): %w", base, err)
	}
	env, done, err := gitx.WithNewFiles(h.Root)
	if err != nil {
		return fmt.Errorf("could not read the files that are not committed: %w", err)
	}
	defer done()
	loose, err := h.uncommitted()
	if err != nil {
		return err
	}
	fmt.Fprintf(h.Out, "repokit gate  %s..HEAD, uncommitted changes included\n", base)

	failed := false
	files, err := h.guardCommits(cfg, gitx.Commits{Args: []string{fork + "..HEAD"}})
	if len(files)+len(loose) == 0 {
		h.note("branch", "nothing differs from "+base+": there was nothing for the rules to review", nil)
	}
	looseErr := h.guardLoose(cfg, loose, env)
	for _, err := range []error{err, looseErr} {
		if errors.Is(err, ErrBlocked) {
			failed = true
		} else if err != nil {
			return err
		}
	}
	if !failed {
		h.ok("secrets, env-files")
	}
	files = unique(append(files, loose...))
	diff, err := rules.BranchDiff(h.Root, fork, env)
	if err != nil {
		return fmt.Errorf("the branch diff did not finish: %w", err)
	}
	if !h.bar(cfg, fork, diff) {
		failed = true
	}
	if cfg.Enabled("file-size") {
		long, err := rules.Grown(h.Root, fork, rules.WorkTree, files, cfg.FileLines())
		if err != nil {
			return err
		}
		h.found("file-size", "split by responsibility", long)
	}
	if err := h.whole(cfg, fork, files); err != nil {
		return err
	}
	switch {
	case cfg == nil:
		h.note("checks", "no "+config.File+": only the rules ran. `repokit setup` explains how to write it", nil)
	case !rulesOnly:
		var cs []config.Check
		for _, c := range cfg.Checks {
			if c.Applies(files) {
				cs = append(cs, c)
			} else {
				fmt.Fprintf(h.Out, "skip %s  nothing changed in %s\n", c.Name, c.When)
			}
		}
		if !runner.Run(h.Out, h.Root, cs, true) {
			failed = true
		}
	}
	if failed {
		fmt.Fprintln(h.Out, "FAIL")
		return ErrBlocked
	}
	fmt.Fprintln(h.Out, "PASS")
	return nil
}

func (h Hook) ok(rule string) { fmt.Fprintf(h.Out, "ok   %s\n", rule) }

func (h Hook) bar(cfg *config.Config, fork, diff string) bool {
	if !cfg.Enabled("lowered-bar") {
		return true
	}
	strict, reasoned, allowed := Judge(cfg, h.Weaker(cfg, fork, diff))
	if len(reasoned) > 0 {
		h.note("lowered-bar", "suppressions with a reason, for the reviewer", reasoned)
	}
	if allowed > 0 {
		h.note("lowered-bar", fmt.Sprintf("%d covered by `allow` in %s", allowed, config.File), nil)
	}
	if len(strict) > 0 {
		h.block("lowered-bar", "this branch makes a check weaker", strict)
		fmt.Fprintf(h.Out, "Fix it, or add an `allow` entry with a reason and an end date to %s\n", config.File)
		return false
	}
	h.ok("lowered-bar")
	return true
}

// Weaker finds what the diff since fork does to make a check pass without fixing the code.
func (h Hook) Weaker(cfg *config.Config, fork, diff string) []rules.Lowered {
	found := rules.Bar(diff)
	if before, err := gitx.Run(h.Root, "show", fork+":"+config.File); err == nil {
		// a config this version cannot read has nothing to compare
		if old, err := config.Parse([]byte(before), h.Version); err == nil {
			found = append(found, rules.ConfigWeakened(old, cfg)...)
		}
	}
	return found
}

func (h Hook) uncommitted() ([]string, error) {
	changed, err := gitx.Files(h.Root, "diff", "--name-only", "-z", "HEAD")
	if err != nil {
		return nil, err
	}
	fresh, err := gitx.NewFiles(h.Root)
	nested := func(f string) bool { return strings.HasSuffix(f, "/") } // a repo of its own
	return append(changed, slices.DeleteFunc(fresh, nested)...), err
}

// guardLoose is the guard for what is not committed yet.
func (h Hook) guardLoose(cfg *config.Config, files, env []string) error {
	files = slices.DeleteFunc(slices.Clone(files), func(f string) bool {
		_, err := os.Lstat(filepath.Join(h.Root, f))
		return err != nil
	})
	if len(files) == 0 {
		return nil
	}
	return h.guard(cfg, files, scope{scans: []secrets.Diff{{Args: []string{"diff", "HEAD"}, Env: env}},
		env:    "It is not committed yet: add it to .gitignore.",
		secret: "It is not committed yet: move the value to an environment variable."})
}
