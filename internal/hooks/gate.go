package hooks

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/rules"
	"github.com/dPeluChe/repokit/internal/runner"
	"github.com/dPeluChe/repokit/internal/secrets"
)

// Gate is the whole review of a branch: every rule on what it changes, then every check.
// It runs the same in a terminal and in CI, and one run shows every problem.
func (h Hook) Gate(base string, rulesOnly, needChecks bool) (*Report, error) {
	h.report = h.newReport()
	return h.report, h.gate(base, rulesOnly, needChecks)
}

func (h Hook) gate(base string, rulesOnly, needChecks bool) error {
	cfg, err := config.Load(h.Root, h.Version)
	if err != nil {
		return err
	}
	again := "repokit gate"
	if base != "" {
		again += " " + gitx.Word(base)
	} else if base = gitx.DefaultBranch(h.Root); base == "" {
		return errors.New("no main branch to compare with: `repokit gate <base>`")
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
	h.report.Base = base
	h.report.blocking = cfg.Blocking()
	fmt.Fprintf(h.Out, "repokit gate  %s..HEAD, uncommitted changes included\n", base)

	failed := false
	files, err := h.guardCommits(cfg, gitx.Commits{Args: []string{fork + "..HEAD"}}, h.here)
	looseErr := h.guardLoose(cfg, loose, env)
	for _, err := range []error{err, looseErr} {
		if errors.Is(err, ErrBlocked) {
			failed = true
		} else if err != nil {
			return err
		}
	}
	files = unique(append(files, loose...))
	if len(files) == 0 {
		why := "nothing differs from " + base
		if failed {
			why = "no file differs from " + base // it was a message
		}
		h.report.add("rules", "skipped", why, nil)
		fmt.Fprintf(h.Out, "skip every rule  %s: there is nothing to review. `repokit gate --all` reads the whole repo\n", why)
	} else if ok, err := h.rules(cfg, fork, files, loose, env, failed); err != nil {
		return err
	} else if !ok {
		failed = true
	}
	nothing, ran, waits := len(files) == 0, 0, cfg != nil
	switch {
	case cfg == nil:
		h.note("checks", "no "+config.File+": only the rules ran. `repokit prompt` explains how to write it", nil)
	case !rulesOnly:
		cs, skip := config.Needed(cfg.Checks, files)
		for _, c := range skip {
			h.report.Checks = append(h.report.Checks, runner.Result{Name: c.Name, Status: "skipped", Command: c.Cmd})
			fmt.Fprintf(h.Out, "skip %s  nothing changed in %s\n", c.Name, c.When)
		}
		if !MayRun(h.Out, h.Root, cfg, cs, h.Yes, again) {
			h.report.add("trust", "blocked", "nobody approved the commands, so no check ran", nil)
			failed, waits = true, false
			break
		}
		results, ok := runner.Run(h.Out, h.Root, cs, cfg.Parallel, true)
		h.report.Checks = append(h.report.Checks, results...)
		ran, failed = len(cs), failed || !ok
	}
	if waits {
		if why := Waiting(h.Root, cfg); why != "" {
			h.note("trust", why, nil)
		}
	}
	none := cfg == nil || len(cfg.Checks) == 0
	if none && needChecks {
		h.block("checks", "--require-checks: "+config.File+" declares none", nil)
		failed = true
	}
	switch {
	case failed:
		h.end("fail", "FAIL")
		return ErrBlocked
	case nothing && ran == 0:
		h.end("nothing-reviewed", "NOTHING REVIEWED  nothing differs from "+base+" and no check ran")
	case nothing:
		h.end("pass", "PASS  the checks only: there was nothing for the rules to review")
	case none && !rulesOnly:
		h.end("rules-only", "RULES ONLY  they pass, but nothing was built, linted or tested: this repo declares no check")
	case ran == 0:
		h.end("rules-only", "PASS  the rules only: no check ran")
	default:
		h.end("pass", "PASS")
	}
	return nil
}

// rules is every rule on what the branch changes. leaked is true when the guard already stopped something.
func (h Hook) rules(cfg *config.Config, fork string, files, loose, env []string, leaked bool) (ok bool, err error) {
	if !leaked {
		h.ok("secrets", "env-files")
	}
	diff, err := rules.BranchDiff(h.Root, fork, env)
	if err != nil {
		return false, fmt.Errorf("the branch diff did not finish: %w", err)
	}
	h.ignored("this branch", diff)
	h.bar(cfg, fork, diff)
	if cfg.Enabled("file-size") {
		long, err := rules.Grown(h.Root, fork, rules.WorkTree, files, cfg.FileLines())
		if err != nil {
			return false, err
		}
		h.found("file-size", "split by responsibility", long)
	}
	if err := h.fileNotes(cfg, fork, diff, files); err != nil {
		return false, err
	}
	if cfg.Enabled("data-files") {
		data, err := h.newData(fork, loose)
		if err != nil {
			return false, err
		}
		h.found("data-files", holdsData, data)
	}
	if err := h.whole(cfg, fork, files); err != nil {
		return false, err
	}
	return !h.report.blocked(), nil
}

// fileNotes are the rules that read files and block only when the repo asks for it, on what is new since fork.
func (h Hook) fileNotes(cfg *config.Config, fork, diff string, files []string) error {
	if cfg.Enabled("swallowed-errors") {
		silent, err := rules.Swallowed(h.Root, fork, diff, files)
		if err != nil {
			return err
		}
		h.found("swallowed-errors", "handle it, report it, or say in a comment inside why it can be ignored", silent)
	}
	if cfg.Enabled("stop-by-name") {
		h.found("stop-by-name", "this can stop a process of another session: save the PID at the start and stop only that one", rules.StopsByName(diff, files))
	}
	endless, exposed := cfg.Enabled("ci-timeout"), cfg.Enabled("ci-hardening")
	if !endless && !exposed {
		return nil
	}
	flows, err := rules.Workflows(h.Root, fork, files)
	if err != nil {
		return err
	}
	if endless {
		h.found("ci-timeout", "a new CI job has no `timeout-minutes`: if it hangs, it runs for up to 6 hours", flows.Endless())
	}
	if exposed {
		h.found("ci-hardening", "a workflow trusts more than it needs", append(flows.Exposed(gitx.Owner(h.Root), h.visibility), flows.Strange(cfg.Runners())...))
	}
	return nil
}

func (h Hook) here(files []string) ([]string, error) { return gitx.Here(h.Root, files) }

// newData looks at each commit, not at the end: what a later one takes out stays in the history.
func (h Hook) newData(fork string, loose []string) ([]string, error) {
	added, err := gitx.Files(h.Root, "log", "--diff-filter=A", "--name-only", "--format=", "-z", fork+"..HEAD")
	if err != nil {
		return nil, err
	}
	had, err := gitx.At(h.Root, "HEAD", loose)
	if err != nil {
		return nil, err
	}
	fresh := slices.DeleteFunc(slices.Clone(loose), func(f string) bool { return slices.Contains(had, f) })
	before := func(f string) string {
		commit, _ := gitx.Run(h.Root, "--literal-pathspecs", "log", "-1", "--format=%H", "--diff-filter=A", fork+"..HEAD", "--", f)
		text, _ := gitx.Run(h.Root, "cat-file", "blob", commit+":"+f)
		return text
	}
	return rules.DataFiles(h.Root, unique(append(added, fresh...)), before), nil
}

func (h Hook) ok(rules ...string) {
	for _, r := range rules {
		h.report.add(r, "ok", "", nil)
	}
	fmt.Fprintf(h.Out, "ok   %s\n", strings.Join(rules, ", "))
}

func (h Hook) bar(cfg *config.Config, fork, diff string) {
	found, on := rules.Weaker(h.Root, h.Version, cfg, fork, diff)
	if !on {
		return
	}
	strict, reasoned, allowed := rules.Judge(cfg, found)
	if idle := rules.Useless(cfg); len(idle) > 0 {
		h.note("lowered-bar", "these `allow` entries cover nothing", idle)
	}
	if len(reasoned) > 0 {
		h.note("lowered-bar", "suppressions with a reason, for the reviewer", reasoned)
	}
	if len(allowed) > 0 {
		h.note("lowered-bar", fmt.Sprintf("%d covered by `allow` in %s, for the reviewer", len(allowed), config.File), allowed)
	}
	fresh, blanket := rules.NewAllows(h.Root, h.Version, cfg, fork, diff)
	if len(fresh) > 0 {
		h.note("lowered-bar", "this branch adds these `allow` entries: a person agrees to each one", fresh)
	}
	if gone, where := rules.FewerTests(diff); gone > 0 {
		h.note("lowered-bar", fmt.Sprintf("%d fewer tests than before this branch: check that what they covered is still covered", gone), where)
	}
	if len(strict) > 0 {
		h.block("lowered-bar", "this branch makes a check weaker", strict)
		fmt.Fprintf(h.Out, "Fix it, or write an exception in %s, for a person to agree to:\n  allow: [{rule: <kind>, files: \"<one glob>\", until: YYYY-MM-DD, why: \"...\"}]\n", config.File)
	}
	if len(blanket) > 0 {
		h.block("lowered-bar", "this branch adds an `allow` that covers too much", blanket)
	}
	if len(strict)+len(blanket) > 0 {
		return
	}
	h.ok("lowered-bar")
}

func (h Hook) uncommitted() ([]string, error) {
	changed, err := gitx.Files(h.Root, "diff", "--name-only", "-z", "HEAD")
	if err != nil {
		return nil, err
	}
	fresh, err := gitx.NewFiles(h.Root)
	fresh = slices.DeleteFunc(fresh, func(f string) bool { return strings.HasSuffix(f, "/") }) // a repo of its own
	var big []string
	for _, f := range fresh {
		if info, err := os.Lstat(filepath.Join(h.Root, f)); err == nil && info.Size() > gitx.MaxNewFile {
			big = append(big, f)
		}
	}
	if len(big) > 0 {
		h.note("uncommitted", "new files over 1 MB are not read until you `git add` them", big)
	}
	return append(changed, fresh...), err
}

// guardLoose is the guard for what is not committed yet.
func (h Hook) guardLoose(cfg *config.Config, files, env []string) error {
	files, err := h.here(files)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return nil
	}
	return h.guard(cfg, files, scope{scans: []secrets.Diff{{Args: []string{"diff", "HEAD"}, Env: env}},
		env:    "It is not committed yet: add it to .gitignore.",
		secret: "It is not committed yet: move the value to an environment variable."})
}
