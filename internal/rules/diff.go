package rules

import (
	"iter"
	"strings"

	"github.com/dPeluChe/repokit/internal/gitx"
)

// diffLine is one line of a -U0 diff. Sign is '-' or '+' for a changed one, which has it no more in Text,
// '@' for the start of a hunk, and 0 for the rest: names of files and renames.
type diffLine struct {
	Sign byte
	Text string
	Line int // in the new file, of an added line or of a hunk
}

// diffLines counts what each hunk says it has: an added "++ x" is not the name of a file.
func diffLines(diff string) iter.Seq[diffLine] {
	return func(yield func(diffLine) bool) {
		removed, added, at := 0, 0, 0
		for l := range strings.SplitSeq(diff, "\n") {
			d := diffLine{Text: l}
			if removed > 0 && strings.HasPrefix(l, "-") {
				removed--
				d = diffLine{'-', l[1:], 0}
			} else if added > 0 && strings.HasPrefix(l, "+") {
				added--
				d = diffLine{'+', l[1:], at}
				at++
			} else if gone, fresh, start, ok := gitx.Hunk(l); ok {
				removed, added, at = gone, fresh, start
				d.Sign, d.Line = '@', start
			}
			if !yield(d) {
				return
			}
		}
	}
}

// headName is the path after "--- " or "+++ ", without a/ or b/. It is empty for /dev/null.
func headName(text string) string {
	if text = strings.TrimSuffix(text[4:], "\t"); text == "/dev/null" {
		return ""
	}
	return text[min(2, len(text)):]
}
