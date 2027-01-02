package hooks

import (
	"fmt"
	"slices"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/rules"
	"github.com/dPeluChe/repokit/internal/runner"
	"github.com/dPeluChe/repokit/internal/tree"
)

// Report is the gate as data, for `--json`.
type Report struct {
	Version string          `json:"version"`
	Base    string          `json:"base,omitempty"`
	Result  string          `json:"result"` // pass, fail, rules-only, nothing-reviewed or audit
	Rules   []Finding       `json:"rules"`
	Checks  []runner.Result `json:"checks"`

	blocking []string // the notes that fail this gate
}

// Finding is what one rule said.
type Finding struct {
	Rule   string   `json:"rule"`
	Status string   `json:"status"` // ok, note, blocked or skipped
	Why    string   `json:"why,omitempty"`
	Lines  []string `json:"lines,omitempty"`
}

func (h Hook) newReport() *Report {
	return &Report{Version: h.Version, Rules: []Finding{}, Checks: []runner.Result{}}
}

func (r *Report) add(rule, status, why string, lines []string) {
	if r != nil { // a commit and a push make none
		r.Rules = append(r.Rules, Finding{rule, status, why, lines})
	}
}

// blocked is true once any rule stopped the gate.
func (r *Report) blocked() bool {
	return slices.ContainsFunc(r.Rules, func(f Finding) bool { return f.Status == "blocked" })
}

// end is the last line of the gate, and its result.
func (h Hook) end(result, line string) {
	h.report.Result = result
	fmt.Fprintln(h.Out, line)
}

// Audit is what the gate would say about files if a branch added the whole repo. It shows what was there before
// repokit, so it never fails.
func (h Hook) Audit() (*Report, error) {
	h.report = h.newReport()
	return h.report, h.audit()
}

func (h Hook) audit() error {
	cfg, err := config.Load(h.Root, h.Version)
	if err != nil {
		return err
	}
	files, err := tree.Own(h.Root)
	if err != nil {
		return err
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
	if err := h.fileNotes(cfg, "", diff, files); err != nil {
		return err
	}
	if cfg.Enabled("data-files") {
		h.found("data-files", holdsData, rules.DataFiles(h.Root, files, nil))
	}
	h.end("audit", "Not looked at here: secrets and lowered-bar, which read what a branch changes, and the checks. See also `repokit docs` and `repokit orphans`")
	return nil
}
