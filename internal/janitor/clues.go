package janitor

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/dPeluChe/repokit/internal/gitx"
)

var (
	squashed = regexp.MustCompile(` \(#(\d+)\)$`)
	bullet   = regexp.MustCompile(`^\s*[*-] `)
)

// readTitles gives the lines of the messages in the main branch, with the pull request that brought each one:
// GitHub writes the titles of the commits in the message of a squash.
func (c clone) readTitles() map[string]string {
	out, _ := gitx.Run(c.root, "log", "--format=%x00%B", c.base)
	from := map[string]string{}
	for message := range strings.SplitSeq(out, "\x00") {
		first, body, _ := strings.Cut(message, "\n")
		number := ""
		if m := squashed.FindStringSubmatch(first); m != nil {
			number = "#" + m[1]
		}
		for _, l := range append(strings.Split(body, "\n"), squashed.ReplaceAllString(first, "")) {
			if l = strings.TrimSpace(bullet.ReplaceAllString(l, "")); l != "" {
				from[l] = number
			}
		}
	}
	return from
}

// landing is a commit of the main branch, and when it was made.
type landing struct {
	sha string
	at  int64
}

func (c clone) readTrees() map[string][]landing {
	out, _ := gitx.Run(c.root, "log", "--format=%T %H %ct", c.base)
	commits := map[string][]landing{}
	for l := range strings.SplitSeq(out, "\n") {
		if f := strings.Fields(l); len(f) == 3 {
			at, _ := strconv.ParseInt(f[2], 10, 64) // 0 is older than any branch, so it proves nothing
			commits[f[0]] = append(commits[f[0]], landing{f[1], at})
		}
	}
	return commits
}

// sameFiles is the commit of the main branch that left every file as this one has them: a squash, or a copy of it.
// One that is not newer proves nothing: the branch can have taken the files of main over its own work. What this
// cannot see is in DESIGN.md.
func (c clone) sameFiles(sha string) string {
	out, _ := gitx.Run(c.root, "log", "-1", "--format=%T %ct", sha)
	tree, when, _ := strings.Cut(out, " ")
	at, err := strconv.ParseInt(when, 10, 64)
	same := c.trees()[tree]
	if err != nil || len(same) == 0 || slices.ContainsFunc(same, func(l landing) bool { return l.at <= at }) {
		return ""
	}
	return same[len(same)-1].sha
}

// undone are the files that the commits of a branch changed and its last one has as they were before it: what was in
// them is nowhere else. Dates do not show it when somebody writes the commit of main again.
func (c clone) undone(sha string) ([]string, error) {
	touched, err := gitx.Files(c.root, "log", "--no-merges", "--format=", "--name-only", "--no-renames", "-z", c.base+".."+sha)
	left, err2 := gitx.Files(c.root, "diff", "--name-only", "--no-renames", "-z", c.base+"..."+sha)
	slices.Sort(touched)
	return slices.DeleteFunc(slices.Compact(touched), func(f string) bool { return slices.Contains(left, f) }), errors.Join(err, err2)
}

// landedElsewhere is a clue and no proof, for a branch whose work went in through other pull requests.
func (c clone) landedElsewhere(sha string) string {
	out, _ := gitx.Run(c.root, "log", "--no-merges", "--format=%s", c.base+".."+sha)
	mine := strings.FieldsFunc(out, func(r rune) bool { return r == '\n' })
	found, prs := 0, []string{}
	for _, title := range mine {
		number, ok := c.titles()[strings.TrimSpace(squashed.ReplaceAllString(title, ""))]
		if !ok {
			continue
		}
		found++
		if number != "" && !slices.Contains(prs, number) {
			prs = append(prs, number)
		}
	}
	if found == 0 {
		return ""
	}
	slices.Sort(prs)
	clue := fmt.Sprintf(". Their titles that are in %s: %d of %d", c.main, found, len(mine))
	if len(prs) > 0 {
		clue += " (" + strings.Join(prs[:min(len(prs), 5)], ", ") + ")"
	}
	return clue
}

// remote are the branches on GitHub whose work is in the main branch, as judge says it of the ones here.
// Nothing deletes them: these are the commands for a person.
func (c clone) remote() (lines []string) {
	if c.prs == nil { // one of them can have a pull request open
		return nil
	}
	for name, sha := range gitx.Heads(c.root, "origin") {
		if i := c.judge(Item{Branch: name, SHA: sha}); name != c.main && i.Fate == Done {
			lines = append(lines, fmt.Sprintf("git push origin --delete %s  # %s; it was at %s", gitx.Quote(name), i.Why, sha[:min(len(sha), 8)]))
		}
	}
	slices.Sort(lines)
	return lines
}
