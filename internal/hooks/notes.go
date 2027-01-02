package hooks

import (
	"fmt"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/migrate"
	"github.com/dPeluChe/repokit/internal/rules"
)

// commitNotes never block and never fail a commit.
func (h Hook) commitNotes(cfg *config.Config, files []string) {
	if slices.Contains(files, ignoreFile) {
		if diff, err := rules.StagedDiff(h.Root); err == nil {
			h.ignored("this commit", diff, gitx.MergeHeads(h.Root)...)
		}
	}
	if len(files) == 0 || h.quiet(cfg) {
		return
	}
	if cfg.Enabled("default-branch") {
		h.defaultBranch()
	}
	if cfg.Enabled("file-size") {
		if long, err := rules.Grown(h.Root, "HEAD", "", files, cfg.FileLines()); err == nil && len(long) > 0 {
			h.note("file-size", "split by responsibility", long)
		}
	}
	if cfg.Enabled("lowered-bar") || slices.Contains(files, config.File) { // the file can turn the rule off
		if diff, err := rules.StagedDiff(h.Root); err == nil {
			found, _ := rules.Weaker(h.Root, h.Version, cfg, "HEAD", diff)
			if strict, _, _ := rules.Judge(cfg, found); len(strict) > 0 {
				h.note("lowered-bar", "this commit makes a check weaker; `repokit gate` blocks it too, unless that check is new in this branch", strict)
			}
		}
	}
	if cfg.Enabled("data-files") {
		added, _ := gitx.Files(h.Root, "diff", "--cached", "--diff-filter=A", "--name-only", "-z") // a note is not worth an error
		if data := rules.DataFiles(h.Root, added, nil); len(data) > 0 {
			h.note("data-files", holdsData, data)
		}
	}
	if locks := pick(files, lockfile); cfg.Enabled("lockfile") && len(locks) > 0 {
		h.note("lockfile", "a new version can leave files out of the lint: `repokit doctor --lint` proves it still sees them", locks)
	}
}

const ignoreFile = ".gitleaksignore"

// ignored names what the secret scan will not say again, so that it does not go in unseen. What the merged
// commits already had was said when it went in.
func (h Hook) ignored(who, diff string, merged ...string) {
	lines := rules.NewlyIgnored(diff)
	for _, sha := range merged {
		had, _ := gitx.Run(h.Root, "show", sha+":"+ignoreFile) // a side without the file had no lines
		lines = slices.DeleteFunc(lines, func(l string) bool { return slices.Contains(strings.Split(had, "\n"), l) })
	}
	if len(lines) > 0 {
		h.note("secrets", who+" adds these lines to "+ignoreFile+": check that none is a real secret", lines)
	}
}

const holdsData = "an archive, a database or a backup stays in the history for good: leave it out of git if it has data of real people"

// quiet: a merge brings other people's changes, and a repo still on flowkit prints its own.
func (h Hook) quiet(cfg *config.Config) bool {
	if cfg == nil && migrate.Wired(h.Root) {
		return true
	}
	return len(gitx.MergeHeads(h.Root)) > 0
}

func (h Hook) defaultBranch() {
	main, published := strings.CutPrefix(gitx.DefaultBranch(h.Root), "origin/")
	if !published {
		return // no PR to ask for yet
	}
	branch, _ := gitx.Run(h.Root, "symbolic-ref", "--quiet", "--short", "HEAD")
	if branch == main {
		h.note("default-branch", "committing on "+branch+": use a branch and a PR, or add `off: [default-branch]`", nil)
	}
}

var (
	lockfile = regexp.MustCompile(`(^|/)(package-lock\.json|pnpm-lock\.yaml|yarn\.lock|bun\.lockb?|npm-shrinkwrap\.json|uv\.lock|poetry\.lock)$`)
	codeFile = regexp.MustCompile(`\.(ts|tsx|js|jsx|mjs|cjs|astro|vue|svelte|rs|py|go|swift|sh)$`)
	doneTask = regexp.MustCompile(`(?m)^\s*[-*]\s+\[[xX]\]`)
)

func pick(files []string, re *regexp.Regexp) (out []string) {
	for _, f := range files {
		if re.MatchString(f) {
			out = append(out, f)
		}
	}
	return out
}

func (h Hook) pushNotes(cfg *config.Config, commits gitx.Commits, files []string) {
	if slices.Contains(files, ignoreFile) {
		args := slices.Concat([]string{"log", "-p", "-U0", "--remerge-diff", "--no-ext-diff", "--format="}, commits.Args, []string{"--", ignoreFile})
		if diff, err := gitx.RunWith(h.Root, nil, commits.Stdin, args...); err == nil {
			h.ignored("this push", diff)
		}
	}
	if h.quiet(cfg) {
		return
	}
	if cfg == nil && len(pick(files, codeFile)) > 0 && h.firstToday("no-config") {
		h.note("checks", "no lint or test ran: this repo has no "+config.File+". `repokit prompt` explains how to write it", nil)
	}
	if cfg.Enabled("docs") && len(pick(files, codeFile)) > 0 && len(pick(files, regexp.MustCompile(`\.mdx?$`))) == 0 {
		h.note("docs", "code changed and no .md did: check that the docs still tell the truth", nil)
	}
	if !cfg.Enabled("done-tasks") {
		return
	}
	for _, f := range []string{"docs/TASK_TODO.md", "TASK_TODO.md"} {
		b, err := os.ReadFile(path.Join(h.Root, f))
		if err != nil {
			continue
		}
		if n := len(doneTask.FindAll(b, -1)); n > 0 && h.firstToday("done-tasks") {
			h.note("done-tasks", fmt.Sprintf("%d finished tasks still in %s: move them to docs/TASK_COMPLETED/", n, f), nil)
		}
		return
	}
}

// firstToday keeps a reminder from becoming noise nobody reads.
func (h Hook) firstToday(name string) bool {
	p, err := gitx.Path(h.Root, "repokit/"+name)
	if err != nil {
		return true
	}
	today := time.Now().Format(time.DateOnly)
	if b, _ := os.ReadFile(p); string(b) == today {
		return false
	}
	_, _ = gitx.Save(h.Root, "repokit/"+name, []byte(today)) // it only means one more reminder
	return true
}
