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
	"time"

	"github.com/dPeluChe/repokit/internal/gitx"
)

// Fate is what to do with one of them. Every doubt lands in Decide: a wrong Done loses work.
type Fate int

const (
	Done Fate = iota
	Decide
	Stays
)

// Item is a branch, or an extra worktree when it has a Folder; Gone when that folder is not there.
type Item struct {
	Branch, SHA, Folder string
	Gone                bool
	Fate                Fate
	Why                 string
	Days                int
}

// Report is the whole clone; Note says what could not be looked up.
type Report struct {
	Base            string
	Items           []Item
	Branches, Trees int
	Note            string
}

const (
	day     = 24 * time.Hour
	inUse   = 4 // days: an agent session that comes back tomorrow still finds its folder
	fields  = "%(refname:short)%1f%(objectname)%1f%(committerdate:unix)"
	between = "\x1f"
)

// Names that a deploy reads: often merged in full, and never finished.
var environment = regexp.MustCompile(`^(main|master|trunk|dev|develop|development|test|qa|uat|stg|stage|staging|preview|prod|production|gh-pages)$`)

type clone struct {
	root, base, main string
	prs              map[string][]pull
	heads            map[string][]pull
	bases            map[string]int
	known            bool
	merged           map[string]bool
}

// Read changes nothing, not even the index of a worktree.
func Read(root string) (r Report, err error) {
	c := clone{root: root, base: gitx.DefaultBranch(root), merged: map[string]bool{}}
	if c.base == "" {
		return r, errors.New("no main or master branch to compare with")
	}
	c.main = strings.TrimPrefix(c.base, "origin/")
	r.Base = c.base
	trees, err := worktrees(root)
	if err != nil {
		return r, err
	}
	out, err := gitx.Run(root, "for-each-ref", "--format="+fields, "refs/heads")
	if err != nil {
		return r, err
	}
	in, err := gitx.Run(root, "for-each-ref", "--merged", c.base, "--format=%(refname:short)", "refs/heads")
	if err != nil {
		return r, err
	}
	for b := range strings.SplitSeq(in, "\n") {
		c.merged[b] = true
	}
	r.Note = c.pulls()

	at := map[string]worktree{}
	for i, t := range trees {
		here := i == 0 || t.folder == root
		if t.branch != "" {
			at[t.branch] = t
		}
		if !here {
			r.Trees++
		}
		if here || t.branch != "" {
			continue
		}
		item := c.judge(Item{SHA: t.sha, Folder: t.folder, Days: age(gitx.Run(root, "log", "-1", "--format=%ct", t.sha))})
		r.Items = append(r.Items, t.judge(item))
	}
	for l := range strings.SplitSeq(out, "\n") {
		f := strings.Split(l, between)
		if len(f) != 3 || f[0] == c.main {
			continue
		}
		t, checkedOut := at[f[0]]
		if checkedOut && (t.folder == trees[0].folder || t.folder == root) {
			continue
		}
		r.Branches++
		item := c.judge(Item{Branch: f[0], SHA: f[1], Days: age(f[2], nil)})
		if checkedOut {
			item.Folder = t.folder
			item = t.judge(item)
		}
		r.Items = append(r.Items, item)
	}
	return r, nil
}

func age(unix string, err error) int {
	s, bad := strconv.ParseInt(unix, 10, 64)
	if err != nil || bad != nil {
		return 0
	}
	return int(time.Since(time.Unix(s, 0)) / day)
}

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
	say := func(f Fate, why string, args ...any) Item {
		i.Fate, i.Why = f, fmt.Sprintf(why, args...)
		return i
	}
	prs := c.prs[i.Branch]
	if len(prs) == 0 {
		prs = c.heads[i.SHA] // a copy with another name, or a worktree without a branch
	}
	for _, p := range prs {
		if p.State == open {
			return say(Stays, "PR #%d is open", p.Number)
		}
	}
	if environment.MatchString(i.Branch) {
		return say(Stays, "by its name, a deploy reads it")
	}
	if n := c.bases[i.Branch]; n > 0 {
		return say(Stays, "PR #%d is open against it", n)
	}
	if c.merged[i.Branch] || i.Branch == "" && c.within(i.SHA, c.base) {
		return say(Done, "every commit is in %s", c.main)
	}
	for _, p := range prs {
		if p.State == merged && p.Base == c.main && (p.SHA == i.SHA || c.within(i.SHA, p.SHA)) {
			return say(Done, "PR #%d merged", p.Number)
		}
	}
	for _, p := range prs {
		switch {
		case p.State == merged && p.Base != c.main:
			return say(Decide, "PR #%d went into %s, not into %s", p.Number, p.Base, c.main)
		case p.State == merged:
			return say(Decide, "it has commits that PR #%d did not merge", p.Number)
		}
	}
	if len(prs) > 0 {
		return say(Decide, "PR #%d was closed without a merge", prs[0].Number)
	}
	n, err := gitx.Run(c.root, "rev-list", "--count", c.base+".."+i.SHA)
	if err != nil {
		return say(Decide, "its commits could not be read")
	}
	if !c.known {
		return say(Decide, "commits that are not in %s: %s, and its PR is unknown", c.main, n)
	}
	return say(Decide, "commits in no PR and not in %s: %s", c.main, n)
}

func (c clone) within(sha, of string) bool {
	_, err := gitx.Run(c.root, "merge-base", "--is-ancestor", sha, of)
	return err == nil
}

type worktree struct {
	folder, branch, sha string
	locked, gone        bool
}

// worktrees gives the main one first, as git does.
func worktrees(root string) (all []worktree, err error) {
	lines, err := gitx.Files(root, "worktree", "list", "--porcelain", "-z")
	for _, l := range lines {
		key, value, _ := strings.Cut(l, " ")
		if key == "worktree" {
			all = append(all, worktree{folder: value})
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

// judge looks at the folder: what only exists there wins over what its commits say.
func (t worktree) judge(i Item) Item {
	stop := func(f Fate, why string) Item {
		i.Fate, i.Why = f, why
		return i
	}
	if t.locked {
		return stop(Stays, "locked")
	}
	if t.gone {
		i.Gone = true
		return stop(i.Fate, "its folder is gone; the commits: "+i.Why)
	}
	out, err := gitx.Run(t.folder, "--no-optional-locks", "status", "--porcelain")
	if err != nil {
		return stop(Decide, "its files could not be read")
	}
	// status folds a folder of ignored files into one line, and a .env inside is not seen
	env, err := gitx.Files(t.folder, "ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--",
		":(glob)**/.env*", ":(exclude,glob)**/node_modules/**")
	if err != nil {
		return stop(Decide, "its files could not be read")
	}
	edits, untracked := 0, 0
	for l := range strings.SplitSeq(out, "\n") {
		switch {
		case l == "":
		case strings.HasPrefix(l, "??"):
			untracked++
		default:
			edits++
		}
	}
	switch days := t.lastUse(); {
	case edits > 0:
		return stop(Stays, fmt.Sprintf("files changed and not committed: %d", edits))
	case i.Fate == Stays:
		return i
	case days < inUse:
		return stop(Stays, "used "+Ago(days))
	case untracked > 0:
		return stop(Decide, fmt.Sprintf("new files that are not in git: %d; the commits: %s", untracked, i.Why))
	case len(env) > 0:
		return stop(Decide, env[0]+" would go with it; the commits: "+i.Why)
	}
	return i
}

// lastUse is the last time git wrote for that folder: a commit, a checkout or a status.
func (t worktree) lastUse() int {
	git, err := gitx.GitDir(t.folder)
	if err != nil {
		return 0
	}
	days := []int{}
	for _, f := range []string{"index", "HEAD", "logs/HEAD"} {
		if info, err := os.Stat(filepath.Join(git, f)); err == nil {
			days = append(days, int(time.Since(info.ModTime())/day))
		}
	}
	if len(days) == 0 {
		return 0
	}
	return slices.Min(days)
}
