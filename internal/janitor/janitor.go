// Package janitor sorts the local branches and extra worktrees of a clone by what deleting them loses.
package janitor

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/hooks"
)

// Fate is what to do with one of them. Every doubt lands in Decide: a wrong Done loses work.
type Fate int

const (
	Done Fate = iota
	Decide
	Stays
)

// Item is a branch, or an extra worktree when it has a Folder.
type Item struct {
	Branch, SHA, Folder string
	Fate                Fate
	Why                 string
	Days                int
	ahead               string // commits that the main branch does not have
}

func (i Item) as(f Fate, why string, args ...any) Item {
	i.Fate, i.Why = f, fmt.Sprintf(why, args...)
	return i
}

// Report is the whole clone; Note says what could not be looked up.
type Report struct {
	Base            string
	Items           []Item
	Branches, Trees int
	Note            string
	Remote          []string // the commands that delete what is left on GitHub, for the person
}

const (
	day   = 24 * time.Hour
	inUse = 4 // days: an agent session that comes back tomorrow still finds its folder
)

// Names that a deploy reads: often merged in full, and never finished.
var environment = regexp.MustCompile(`^(main|master|trunk|dev|develop|development|test|qa|uat|stg|stage|staging|preview|prod|production|gh-pages)$`)

type clone struct {
	root, base, main string
	prs, heads       map[string][]pull // by branch and by last commit; nil when GitHub did not answer
	bases            map[string]int
	landed           []pull // merged into main, with their commits here
	titles           func() map[string]string
	trees            func() map[string][]landing // the commits of main by their files
}

// Read changes nothing, not even the index of a worktree.
func Read(root string) (r Report, err error) {
	// set by a git alias or a hook, they would answer for one worktree when asked about another
	for _, name := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE"} {
		if err := os.Unsetenv(name); err != nil {
			return r, err
		}
	}
	c := clone{root: root, base: gitx.DefaultBranch(root)}
	if c.base == "" {
		return r, errors.New("no main or master branch to compare with")
	}
	c.main = strings.TrimPrefix(c.base, "origin/")
	c.titles, c.trees = sync.OnceValue(c.readTitles), sync.OnceValue(c.readTrees)
	r.Base = c.base
	trees, err := worktrees(root)
	if err != nil {
		return r, err
	}
	out, err := gitx.Run(root, "for-each-ref", "--format=%(refname:lstrip=2) %(objectname) %(committerdate:unix) %(ahead-behind:"+c.base+")", "refs/heads")
	if err != nil {
		return r, err
	}
	r.Note = c.pulls()

	at := map[string]worktree{}
	for _, t := range trees {
		if t.branch != "" {
			at[t.branch] = t
		}
		if t.here {
			continue
		}
		r.Trees++
		if t.branch == "" {
			when, _ := gitx.Run(root, "log", "-1", "--format=%ct", t.sha)
			ahead, _ := gitx.Run(root, "rev-list", "--count", c.base+".."+t.sha)
			r.Items = append(r.Items, t.judge(c.judge(Item{SHA: t.sha, Folder: t.folder, Days: age(when), ahead: ahead})))
		}
	}
	for l := range strings.SplitSeq(out, "\n") {
		f := strings.Fields(l) // name, commit, date, ahead, behind
		if len(f) != 5 || f[0] == c.main || at[f[0]].here {
			continue
		}
		r.Branches++
		item := c.judge(Item{Branch: f[0], SHA: f[1], Folder: at[f[0]].folder, Days: age(f[2]), ahead: f[3]})
		if item.Folder != "" {
			item = at[f[0]].judge(item)
		}
		r.Items = append(r.Items, item)
	}
	r.Remote = c.remote()
	return r, nil
}

// Deletable is what Delete takes: finished, and not in any worktree.
func (r Report) Deletable() (some []Item) {
	for _, i := range r.Items {
		if i.Fate == Done && i.Folder == "" {
			some = append(some, i)
		}
	}
	return some
}

// Commands are for the person to run: a folder can hold files that git does not have.
func (r Report) Commands() (lines []string) {
	for _, i := range r.Items {
		if i.Fate == Done && i.Folder != "" {
			lines = append(lines, "git worktree remove "+gitx.Quote(i.Folder))
		}
	}
	return lines
}

func age(unix string) int {
	s, err := strconv.ParseInt(unix, 10, 64)
	if err != nil {
		return 0
	}
	return daysSince(time.Unix(s, 0))
}

func daysSince(t time.Time) int { return int(time.Since(t) / day) }

// Ago says the days as a person would.
func Ago(days int) string {
	switch days {
	case 0:
		return "today"
	case 1:
		return "yesterday"
	}
	return fmt.Sprintf("%d days ago", days)
}

// judge looks at the commits: would they still be somewhere?
func (c clone) judge(i Item) Item {
	prs := c.prs[i.Branch]
	if len(prs) == 0 {
		prs = c.heads[i.SHA] // a copy with another name, or a worktree without a branch
	}
	for _, p := range prs {
		if p.State == open {
			return i.as(Stays, "PR #%d is open", p.Number)
		}
	}
	if environment.MatchString(i.Branch) {
		return i.as(Stays, "by its name, a deploy reads it")
	}
	if n := c.bases[i.Branch]; n > 0 {
		return i.as(Stays, "PR #%d is open against it", n)
	}
	if i.ahead == "0" {
		return i.as(Done, "every commit is in %s", c.main)
	}
	for _, p := range prs {
		if p.State == merged && p.Base == c.main && (p.SHA == i.SHA || c.within(i.SHA, p.SHA)) {
			return i.as(Done, "PR #%d merged", p.Number)
		}
	}
	if n := c.carried(i.SHA); n > 0 {
		return i.as(Done, "PR #%d has its commits, and is merged", n)
	}
	if same := c.sameFiles(i.SHA); same != "" {
		same = fmt.Sprintf("the same files as %s in %s", same[:min(len(same), 8)], c.main)
		lost, err := c.undone(i.SHA)
		switch {
		case err != nil:
			return i.as(Decide, "%s, and its commits could not be read", same)
		case len(lost) > 0:
			return i.as(Decide, "%s, and its commits also changed files that it has again as they were: %d, such as %s", same, len(lost), lost[0])
		}
		return i.as(Done, "%s", same)
	}
	for _, p := range prs {
		switch {
		case p.State == merged && p.Base != c.main:
			return i.as(Decide, "PR #%d went into %s, not into %s", p.Number, p.Base, c.main)
		case p.State == merged:
			return i.as(Decide, "it has commits that PR #%d did not merge", p.Number)
		}
	}
	if len(prs) > 0 {
		return i.as(Decide, "PR #%d was closed without a merge", prs[0].Number)
	}
	if c.prs == nil {
		return i.as(Decide, "commits that are not in %s: %s, and its PR is unknown", c.main, i.ahead)
	}
	return i.as(Decide, "commits in no PR and not in %s: %s%s", c.main, i.ahead, c.landedElsewhere(i.SHA))
}

func (c clone) within(sha, of string) bool {
	_, err := gitx.Run(c.root, "merge-base", "--is-ancestor", sha, of)
	return err == nil
}

type worktree struct {
	folder, branch, sha string
	git                 string // where git keeps its state: it outlives the folder
	here                bool   // the main one, or the one the person stands in
	locked, gone        bool
}

// worktrees gives the main one first, as git does.
func worktrees(root string) (all []worktree, err error) {
	states, err := stateDirs(root)
	if err != nil {
		return nil, err
	}
	lines, err := gitx.Files(root, "worktree", "list", "--porcelain", "-z")
	for _, l := range lines {
		key, value, _ := strings.Cut(l, " ")
		if key == "worktree" {
			all = append(all, worktree{folder: value, git: states[value], here: len(all) == 0 || value == root})
			continue
		}
		t := &all[len(all)-1]
		switch key {
		case "HEAD":
			t.sha = value
		case "branch":
			t.branch = strings.TrimPrefix(value, "refs/heads/")
		case "locked":
			t.locked = true
		case "prunable":
			t.gone = true
		}
	}
	return all, err
}

// stateDirs maps the folder of each extra worktree to its directory inside .git.
func stateDirs(root string) (map[string]string, error) {
	common, err := gitx.CommonDir(root)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(filepath.Join(common, "worktrees"))
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	dirs := map[string]string{}
	for _, e := range entries {
		link := filepath.Join(common, "worktrees", e.Name(), "gitdir")
		b, err := os.ReadFile(link)
		if err != nil {
			continue // judge says that its state could not be read
		}
		to := strings.TrimSpace(string(b))
		if !filepath.IsAbs(to) {
			to = filepath.Join(filepath.Dir(link), to)
		}
		dirs[filepath.Dir(to)] = filepath.Dir(link)
	}
	return dirs, nil
}

var operations = []struct{ file, name string }{
	{"rebase-merge", "rebase"}, {"rebase-apply", "rebase or am"}, {"BISECT_LOG", "bisect"}, {"MERGE_HEAD", "merge"},
	{"CHERRY_PICK_HEAD", "cherry-pick"}, {"REVERT_HEAD", "revert"}, {"sequencer", "cherry-pick or revert"},
}

// halfDone names what git was in the middle of: that progress is in no commit.
func (t worktree) halfDone() string {
	for _, o := range operations {
		if _, err := os.Lstat(filepath.Join(t.git, o.file)); err == nil {
			return o.name
		}
	}
	return ""
}

// judge looks at the folder: what only exists there wins over what its commits say.
func (t worktree) judge(i Item) Item {
	if t.locked {
		return i.as(Stays, "locked")
	}
	if t.git == "" && !t.gone {
		t.git, _ = gitx.GitDir(t.folder)
	}
	if t.git == "" {
		return i.as(Decide, "its state in git could not be read")
	}
	if name := t.halfDone(); name != "" {
		return i.as(Stays, "in the middle of a %s", name)
	}
	if t.gone {
		// what was staged is still in its index, and nowhere else
		staged, err := gitx.Files(filepath.Dir(t.git), "--git-dir="+t.git, "diff-index", "--cached", "--name-only", "-z", "HEAD", "--")
		if err != nil {
			return i.as(Decide, "its folder is gone, and what was staged there could not be read")
		}
		if len(staged) > 0 {
			return i.as(Decide, "its folder is gone, with files staged and not committed: %d; the commits: %s", len(staged), i.Why)
		}
		return i.as(i.Fate, "its folder is gone; the commits: %s", i.Why)
	}
	edits, err := gitx.Files(t.folder, "--no-optional-locks", "status", "--porcelain", "-z", "--no-renames", "--untracked-files=no")
	added, err2 := gitx.NewFiles(t.folder)
	env, err3 := t.env()
	unseen, err4 := t.unseen()
	switch days := t.lastUse(); {
	case errors.Join(err, err2, err3, err4) != nil:
		return i.as(Decide, "its files could not be read")
	case len(edits) > 0:
		return i.as(Stays, "files changed and not committed: %d", len(edits))
	case i.Fate == Stays:
		return i
	case days < inUse:
		return i.as(Stays, "used %s", Ago(days))
	case len(added) > 0:
		return i.as(Decide, "new files that are not in git: %d; the commits: %s", len(added), i.Why)
	case len(env) > 0:
		return i.as(Decide, "%s would go with it; the commits: %s", env[0], i.Why)
	case unseen != "":
		return i.as(Decide, "%s; the commits: %s", unseen, i.Why)
	}
	return i
}

// env lists the ignored .env files. .envrc is not one for the commit hook, but it can hold keys.
func (t worktree) env() ([]string, error) {
	files, err := gitx.Files(t.folder, "ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--",
		":(glob)**/.env*", ":(exclude,glob)**/node_modules/**")
	return slices.DeleteFunc(files, func(f string) bool { return !hooks.IsEnv(f) && filepath.Base(f) != ".envrc" }), err
}

// unseen finds what git status keeps quiet about, and git worktree remove deletes: files inside a submodule's
// folder, and tracked files marked skip-worktree or assume-unchanged.
func (t worktree) unseen() (string, error) {
	entries, err := gitx.Files(t.folder, "ls-files", "-v", "-s", "-z")
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		meta, name, _ := strings.Cut(e, "\t") // tag, mode, object and stage
		tag, rest, _ := strings.Cut(meta, " ")
		path := filepath.Join(t.folder, name)
		switch {
		case strings.HasPrefix(rest, "160000 "):
			inside, err := os.ReadDir(path)
			if err != nil && !os.IsNotExist(err) {
				return "", err
			}
			if len(inside) > 0 {
				return "the submodule " + name + " has files in its folder", nil
			}
		case tag == "S" || tag != strings.ToUpper(tag):
			if _, err := os.Lstat(path); err == nil {
				return name + " is marked so that git does not see its changes", nil
			}
		}
	}
	return "", nil
}

// lastUse is the last time git wrote for that folder: a commit, a checkout or a status.
func (t worktree) lastUse() int {
	var last time.Time
	for _, f := range []string{"index", "HEAD", "logs/HEAD"} {
		if info, err := os.Stat(filepath.Join(t.git, f)); err == nil && info.ModTime().After(last) {
			last = info.ModTime()
		}
	}
	if last.IsZero() {
		return 0
	}
	return daysSince(last)
}
