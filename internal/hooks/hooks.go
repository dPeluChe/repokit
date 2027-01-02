// Package hooks is what runs on commit and on push.
package hooks

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/report"
	"github.com/dPeluChe/repokit/internal/runner"
)

// ErrBlocked means the reason is already printed.
var ErrBlocked = errors.New("blocked")

type Hook struct {
	Root    string
	Version string
	Out     io.Writer
	Yes     bool    // run the commands of a clone that nobody approved
	report  *Report // of the gate
}

func (h Hook) say(format string, a ...any) { fmt.Fprintf(h.Out, "repokit: "+format+"\n", a...) }

func (h Hook) note(rule, why string, lines []string) {
	h.report.add(rule, "note", why, lines)
	fmt.Fprintf(h.Out, "note %s  %s\n", rule, why)
	h.list(lines)
}

func (h Hook) block(rule, why string, lines []string) {
	h.report.add(rule, "blocked", why, lines)
	fmt.Fprintf(h.Out, "BLOCKED %s  %s\n", rule, why)
	h.list(lines)
}

func (h Hook) list(lines []string) {
	report.List(h.Out, lines, maxListed)
	if h.report != nil && len(lines) > maxListed {
		fmt.Fprintln(h.Out, "  the same command with `--json` has all of them")
	}
}

const maxListed = 10

func (h Hook) PreCommit() error {
	cfg, cfgErr := config.Load(h.Root, h.Version)
	files, err := gitx.Staged(h.Root)
	if err != nil {
		return err
	}
	if err := h.guardStaged(cfg, files); err != nil {
		return err
	}
	if cfgErr != nil {
		return cfgErr
	}
	h.commitNotes(cfg, files)
	if cfg == nil {
		return nil
	}
	cs, _ := config.Needed(cfg.Named(cfg.Commit), files)
	return h.checks(cfg, cs, nil)
}

func (h Hook) CommitMsg(file string) error {
	cfg, _ := config.Load(h.Root, h.Version) // pre-commit already reported a broken config
	if !cfg.Enabled("agent-signature") {
		return nil
	}
	n, err := stripFile(file)
	if n > 0 {
		h.say("removed the agent signature from the commit message")
	}
	return err
}

// PrePush gets the URL it pushes to and what git writes to the hook.
func (h Hook) PrePush(url, stdin string) error {
	cfg, cfgErr := config.Load(h.Root, h.Version)
	pushes := gitx.ParsePushes(stdin)
	if len(pushes) == 0 {
		return cfgErr
	}
	commits := gitx.ToPush(h.Root, url, pushes)
	files, err := h.guardCommits(cfg, commits, func(files []string) ([]string, error) { return h.pushed(files, pushes) })
	if err != nil {
		return err
	}
	if cfgErr != nil {
		return cfgErr
	}
	if len(files) == 0 {
		return nil
	}
	h.pushNotes(cfg, commits, files)
	if cfg == nil || len(cfg.Push) == 0 {
		return nil
	}
	cs := config.Due(cfg.Named(cfg.Push), files)
	if len(cs) == 0 && config.OnlyDocs(files) {
		h.say("only .md files in this push: checks skipped")
	}
	return h.checks(cfg, cs, pushes)
}

// sayWhatIsRead: the checks read the folder, so what is not in the push can break or save them.
func (h Hook) sayWhatIsRead(cs []config.Check, pushes []gitx.Push) {
	head, _ := gitx.Run(h.Root, "rev-parse", "--verify", "--quiet", "HEAD")
	if !slices.Contains(h.tips(pushes), head) {
		h.say("pushing %s, which is not checked out: the checks run on the files you have now", pushes[0].LocalRef)
	}
	loose, err := h.uncommitted()
	loose = slices.DeleteFunc(loose, func(f string) bool { return len(config.Due(cs, []string{f})) == 0 && config.OnlyDocs([]string{f}) })
	if err != nil || len(loose) == 0 {
		return
	}
	what := loose[0]
	if n := len(loose) - 1; n > 0 {
		what += fmt.Sprintf(" and %d more", n)
	}
	h.say("not in this push, but the checks read it too and can pass or fail because of it: %s", what)
}

// tips are the commits this push leaves at the end of each branch.
func (h Hook) tips(pushes []gitx.Push) []string {
	var shas []string
	for _, p := range pushes {
		shas = append(shas, p.LocalSHA)
	}
	return gitx.Resolve(h.Root, shas)
}

// pushed are the files that the branches of this push end up with.
func (h Hook) pushed(files []string, pushes []gitx.Push) (left []string, err error) {
	for _, tip := range h.tips(pushes) {
		has, err := gitx.At(h.Root, tip, files)
		if err != nil {
			return nil, err
		}
		left = append(left, has...)
	}
	return unique(left), nil
}

// checks has no pushes on a commit. Commands nobody approved never run: a commit goes on, because
// nothing leaves the machine yet.
func (h Hook) checks(cfg *config.Config, cs []config.Check, pushes []gitx.Push) error {
	if len(cs) == 0 {
		return nil
	}
	if !Trusted(h.Root, cfg) {
		why := fmt.Sprintf("%s did NOT run: nobody approved the commands in %s for this clone, or they changed", strings.Join(config.Names(cs), ", "), config.File)
		if len(pushes) == 0 {
			h.say("%s. Read them, then run `repokit trust`", why)
			return nil
		}
		h.block("trust", why, nil)
		fmt.Fprintf(h.Out, "An agent stops here and asks the person, who reads %s and runs:\n  cd %s && repokit trust\nThen push again. For several repos at once: `repokit trust --repos <folder>`\n",
			filepath.Join(h.Root, config.File), gitx.Quote(h.Root))
		return ErrBlocked
	}
	if len(pushes) > 0 {
		h.sayWhatIsRead(cs, pushes)
	}
	if _, ok := runner.Run(h.Out, h.Root, cs, cfg.Parallel, false); !ok {
		return ErrBlocked
	}
	return nil
}
