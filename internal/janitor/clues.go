package janitor

import (
	"fmt"
	"regexp"
	"slices"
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

func (c clone) readTrees() map[string][]string {
	out, _ := gitx.Run(c.root, "log", "--format=%T %H", c.base)
	commits := map[string][]string{}
	for l := range strings.SplitSeq(out, "\n") {
		if tree, sha, ok := strings.Cut(l, " "); ok {
			commits[tree] = append(commits[tree], sha)
		}
	}
	return commits
}

// sameFiles is the commit of the main branch that left every file as this one has them: a squash, or a copy of it.
// One from before the branch proves the opposite: the branch went back to it, and what it tried is nowhere else.
func (c clone) sameFiles(sha string) string {
	tree, err := gitx.Run(c.root, "rev-parse", sha+"^{tree}")
	if err != nil {
		return ""
	}
	same := c.trees()[tree]
	if len(same) == 0 || slices.ContainsFunc(same, func(s string) bool { return c.within(s, sha) }) {
		return ""
	}
	return same[len(same)-1] // the first one that had them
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
	if len(c.prs) == 0 {
		return nil
	}
	for name, sha := range gitx.Heads(c.root, "origin") {
		if i := c.judge(Item{Branch: name, SHA: sha}); name != c.main && i.Fate == Done {
			lines = append(lines, fmt.Sprintf("git push origin --delete %s  # %s", gitx.Quote(name), i.Why))
		}
	}
	slices.Sort(lines)
	return lines
}
