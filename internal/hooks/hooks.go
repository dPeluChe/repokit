// Package hooks is what runs on commit and on push.
package hooks

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/migrate"
	"github.com/dPeluChe/repokit/internal/report"
	"github.com/dPeluChe/repokit/internal/rules"
	"github.com/dPeluChe/repokit/internal/runner"
	"github.com/dPeluChe/repokit/internal/secrets"
)

// ErrBlocked means the reason is already printed.
var ErrBlocked = errors.New("blocked")

type Hook struct {
	Root    string
	Version string
	Out     io.Writer
	Report  *Report // when somebody wants the outcome as data
}

func (h Hook) say(format string, a ...any) { fmt.Fprintf(h.Out, "repokit: "+format+"\n", a...) }

func (h Hook) note(rule, why string, lines []string) {
	h.Report.add(rule, "note", why, lines)
	fmt.Fprintf(h.Out, "note %s  %s\n", rule, why)
	report.List(h.Out, lines, maxListed)
}

func (h Hook) block(rule, why string, lines []string) {
	h.Report.add(rule, "blocked", why, lines)
	fmt.Fprintf(h.Out, "BLOCKED %s  %s\n", rule, why)
	report.List(h.Out, lines, maxListed)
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
	files, err := h.guardCommits(cfg, gitx.ToPush(h.Root, url, pushes), func(files []string) ([]string, error) { return h.pushed(files, pushes) })
	if err != nil {
		return err
	}
	if cfgErr != nil {
		return cfgErr
	}
	if len(files) == 0 {
		return nil
	}
	h.pushNotes(cfg, files)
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

// guardStaged looks at what the next commit adds. In a merge, that is what neither side
// had: somebody else's file is not this person's to fix.
func (h Hook) guardStaged(cfg *config.Config, files []string) error {
	if len(files) == 0 {
		return nil
	}
	in := scope{scans: []secrets.Diff{{Args: []string{"diff", "--cached"}}},
		env:    "Unstage it with `git restore --staged <file>`. A template can be named .env.example",
		secret: "Move the value to an environment variable and stage the file again."}
	if theirs := gitx.MergeHeads(h.Root); len(theirs) > 0 {
		var err error
		if files, in.scans, err = h.own(append([]string{"HEAD"}, theirs...), "--cached"); err != nil {
			return err
		}
	}
	return h.guard(cfg, files, in)
}

// own is what a merge has and none of its parents had. after is the other side of the diff.
func (h Hook) own(parents []string, after string) (files []string, scans []secrets.Diff, err error) {
	for i, p := range parents {
		args := []string{"diff", p, after}
		if after == "--cached" {
			args = []string{"diff", after, p}
		}
		changed, err := gitx.Files(h.Root, append(args, "--no-renames", "--name-only", "--diff-filter=ACMRT", "-z")...)
		if err != nil {
			return nil, nil, err
		}
		if i == 0 {
			files = changed
		} else {
			files = slices.DeleteFunc(files, func(f string) bool { return !slices.Contains(changed, f) })
		}
		scans = append(scans, secrets.Diff{Args: args})
	}
	return files, scans, nil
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

// guardCommits returns every file the commits touch, deleted ones and both sides of a merge
// too: there is nothing to guard in them, but they can break the build.
func (h Hook) guardCommits(cfg *config.Config, commits gitx.Commits, left func([]string) ([]string, error)) ([]string, error) {
	plain, err := gitx.NoAttributes(h.Root)
	if err != nil {
		return nil, err
	}
	list := func(args ...string) ([]string, error) {
		args = append(append([]string{plain, "log", "--no-renames", "--name-only", "--format=", "-z"}, args...), commits.Args...)
		files, err := gitx.FilesWith(h.Root, commits.Stdin, append(args, "--")...)
		return unique(files), err
	}
	all, err := list("-m")
	if err != nil || len(all) == 0 {
		return nil, err
	}
	added, err := list("--remerge-diff", "--diff-filter=ACMRT")
	if err != nil {
		return nil, err
	}
	in := scope{scans: []secrets.Diff{secrets.Commits(commits)},
		env:    "It is in a commit not pushed yet: take it out of that commit, and change the keys if they were real.",
		secret: "It is in a commit not pushed yet: change the key, then take it out of that commit.", left: left}
	if err := h.guard(cfg, added, in); err != nil {
		return all, err
	}
	// --remerge-diff shows nothing for a merge of three or more
	wide, err := gitx.RunWith(h.Root, nil, commits.Stdin, slices.Concat([]string{"log", "--min-parents=3", "--format=%H %P"}, commits.Args, []string{"--"})...)
	if err != nil {
		return nil, err
	}
	for l := range strings.Lines(wide) {
		shas := strings.Fields(l)
		files, scans, err := h.own(shas[1:], shas[0])
		if err != nil {
			return nil, err
		}
		in.scans = scans
		if err := h.guard(cfg, files, in); err != nil {
			return all, err
		}
	}
	return all, nil
}

func unique(files []string) []string {
	slices.Sort(files)
	return slices.Compact(files)
}

var (
	envFile     = regexp.MustCompile(`(^|/)\.env(\.[^/]+)?$`)
	envTemplate = regexp.MustCompile(`(?i)\.env(\.[^/]+)*\.(example|ejemplo|sample|template|dist)$`)
)

// IsEnv is true for a real .env file, false for a template.
func IsEnv(file string) bool { return envFile.MatchString(file) && !envTemplate.MatchString(file) }

// scope is where guard looks and how to fix what it finds there.
type scope struct {
	scans       []secrets.Diff // a finding counts when all of them have it
	env, secret string
	left        func([]string) ([]string, error) // the files that are still there after the last commit
}

// scan returns the findings that are in every diff of the scope. The line is the one in the
// new file, so the same finding has the same place in each.
func (h Hook) scan(diffs []secrets.Diff) ([]secrets.Finding, error) {
	var found []secrets.Finding
	for i, d := range diffs {
		if i == 0 {
			d.Unread = func(file, why string) {
				h.note("secrets", file+" "+why+": nobody looked for secrets in all of it. Check it yourself", nil)
			}
		}
		now, err := secrets.Scan(h.Root, d)
		if err != nil {
			return nil, fmt.Errorf("the secret scan did not finish: %w", err)
		}
		if i > 0 {
			now = slices.DeleteFunc(now, func(f secrets.Finding) bool {
				return !slices.ContainsFunc(found, func(g secrets.Finding) bool { return f.Place() == g.Place() })
			})
		}
		if found = now; len(found) == 0 {
			return nil, nil
		}
	}
	return found, nil
}

// guard holds the rules that block.
func (h Hook) guard(cfg *config.Config, files []string, in scope) error {
	var envs, outside []string
	for _, f := range files {
		if IsEnv(f) {
			envs = append(envs, f)
		}
		if !cfg.Takes(f) {
			outside = append(outside, f)
		}
	}
	blocked := false
	if len(outside) > 0 && in.left != nil {
		var err error
		if outside, err = in.left(outside); err != nil { // an earlier commit could touch one that the list still had
			return err
		}
	}
	if len(outside) > 0 {
		blocked = true
		h.block("only", "this repo takes only the files listed under `only` in "+config.File, outside)
		fmt.Fprintln(h.Out, "It is probably the root of a workspace: commit inside the project's own repo.")
	}
	if len(envs) > 0 && cfg.Enabled("env-files") {
		blocked = true
		h.block("env-files", ".env files never go into a commit", envs)
		fmt.Fprintln(h.Out, in.env)
	}
	found, err := h.scan(in.scans)
	if err != nil {
		return err
	}
	if len(found) > 0 {
		blocked = true
		var lines []string
		for _, f := range found {
			lines = append(lines, f.String())
		}
		h.block("secrets", "possible secrets", lines)
		fmt.Fprintln(h.Out, in.secret)
		fmt.Fprintf(h.Out, "Only if it is not a secret, add this line to .gitleaksignore: %s\n", found[0].Fingerprint)
	}
	if blocked {
		return ErrBlocked
	}
	return nil
}

// commitNotes never block and never fail a commit.
func (h Hook) commitNotes(cfg *config.Config, files []string) {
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

func (h Hook) pushNotes(cfg *config.Config, files []string) {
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
		fmt.Fprintln(h.Out, "Read them, then run `repokit trust` and push again. If somebody else changed them, ask the person first.")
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
