package hooks

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/rules"
	"github.com/dPeluChe/repokit/internal/runner"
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
	fmt.Fprintf(h.Out, "repokit gate  %s..HEAD, uncommitted changes included\n", base)

	failed := false
	files, err := h.guardCommits(cfg, []string{fork + "..HEAD"})
	switch {
	case errors.Is(err, ErrBlocked):
		failed = true
	case err != nil:
		return err
	default:
		h.ok("secrets, env-files")
	}
	diff, err := rules.BranchDiff(h.Root, fork)
	if err != nil {
		return fmt.Errorf("the branch diff did not finish: %w", err)
	}
	if !h.bar(cfg, fork, diff) {
		failed = true
	}
	files = append(files, h.uncommitted()...)
	if cfg.Enabled("file-size") {
		if long, err := rules.Grown(h.Root, fork, "HEAD", unique(files), cfg.FileLines()); err != nil {
			return err
		} else if len(long) > 0 {
			h.note("file-size", "split by responsibility", long)
		} else {
			h.ok("file-size")
		}
	}
	switch {
	case cfg == nil:
		h.note("checks", "no "+config.File+": only the rules ran. `repokit init` writes one", nil)
	case !rulesOnly:
		var cs []config.Check
		for _, c := range cfg.Checks {
			if applies(c, files) {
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
	found := rules.Bar(diff)
	if before, err := gitx.Run(h.Root, "show", fork+":"+config.File); err == nil {
		// a config this version cannot read has nothing to compare
		if old, err := config.Parse([]byte(before), h.Version); err == nil {
			found = append(found, rules.ConfigWeakened(old, cfg)...)
		}
	}
	strict, reasoned, allowed := Judge(cfg, found)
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

func (h Hook) uncommitted() []string {
	changed, _ := gitx.Files(h.Root, "diff", "--name-only", "-z", "HEAD")
	fresh, _ := gitx.Files(h.Root, "ls-files", "-o", "-z", "--exclude-standard")
	return append(changed, fresh...)
}

func unique(files []string) []string {
	files = slices.Clone(files)
	slices.Sort(files)
	return slices.Compact(files)
}

// InCI is true where nobody is typing.
func InCI() bool { return os.Getenv("CI") != "" }
