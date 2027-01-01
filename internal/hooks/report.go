package hooks

import (
	"fmt"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/rules"
	"github.com/dPeluChe/repokit/internal/runner"
	"github.com/dPeluChe/repokit/internal/tree"
)

// Report is the gate as data, for `--json`. A nil one takes everything and keeps nothing.
type Report struct {
	Version string          `json:"version"`
	Base    string          `json:"base,omitempty"`
	Result  string          `json:"result"` // pass, fail, rules-only, nothing-reviewed or audit
	Rules   []Finding       `json:"rules"`
	Checks  []runner.Result `json:"checks"`
}

// Finding is what one rule said.
type Finding struct {
	Rule   string   `json:"rule"`
	Status string   `json:"status"` // ok, note, blocked or skipped
	Why    string   `json:"why,omitempty"`
	Lines  []string `json:"lines,omitempty"`
}

func (r *Report) add(rule, status, why string, lines []string) {
	if r != nil {
		r.Rules = append(r.Rules, Finding{rule, status, why, lines})
	}
}

func (r *Report) check(results ...runner.Result) {
	if r != nil {
		r.Checks = append(r.Checks, results...)
	}
}

func (r *Report) against(base string) {
	if r != nil {
		r.Base = base
	}
}

// end is the last line of the gate, and its result.
func (h Hook) end(result, line string) {
	if h.Report != nil {
		h.Report.Result = result
	}
	fmt.Fprintln(h.Out, line)
}

// Audit is what the gate would say about files if a branch added the whole repo. It shows what was there before
// repokit, so it never fails.
func (h Hook) Audit() error {
	cfg, err := config.Load(h.Root, h.Version)
	if err != nil {
		return err
	}
	all, err := gitx.AllFiles(h.Root)
	if err != nil {
		return err
	}
	var files []string
	for _, f := range all {
		if !tree.Borrowed(f) {
			files = append(files, f)
		}
	}
	empty, err := gitx.EmptyTree(h.Root)
	if err != nil {
		return err
	}
	env, done, err := gitx.WithNewFiles(h.Root)
	if err != nil {
		return fmt.Errorf("could not read the files that are not committed: %w", err)
	}
	defer done()
	diff, err := rules.BranchDiff(h.Root, empty, env)
	if err != nil {
		return fmt.Errorf("the diff of the whole repo did not finish: %w", err)
	}
	fmt.Fprintf(h.Out, "repokit gate --all  the %d files of this repo, not a branch: nothing here blocks\n", len(files))
	if cfg.Enabled("file-size") {
		h.found("file-size", fmt.Sprintf("more than %d lines of code: split by responsibility", cfg.FileLines()), rules.Long(h.Root, files, cfg.FileLines()))
	}
	if err := h.fileNotes(cfg, empty, diff, files); err != nil {
		return err
	}
	if cfg.Enabled("data-files") {
		h.found("data-files", holdsData, rules.DataFiles(h.Root, files, nil))
	}
	h.end("audit", "Not looked at here: secrets and lowered-bar, which read what a branch changes, and the checks. See also `repokit docs` and `repokit orphans`")
	return nil
}
