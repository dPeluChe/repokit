package hooks

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/tree"
)

// whole looks at the entire repo and says only what this branch caused: a file it leaves
// with nobody to name it, and a doc that points at something the branch moved or misspelled.
func (h Hook) whole(cfg *config.Config, fork string, files []string, diff string) error {
	links, orphans := cfg.Enabled("doc-links"), cfg.Enabled("orphans")
	if len(files) == 0 || !links && !orphans {
		return nil
	}
	t, err := tree.Read(h.Root)
	if err != nil {
		return err
	}
	if links {
		gone, err := gitx.Files(h.Root, "diff", "--no-renames", "--name-only", "--diff-filter=D", "-z", fork)
		if err != nil {
			return err
		}
		files := append(gone, files...)
		var lines []string
		for _, b := range tree.Docs(t) {
			to := path.Join(path.Dir(b.File), b.Target)
			if !b.Note && (slices.Contains(files, b.File) || slices.Contains(files, to)) || b.Note && slices.Contains(files, path.Clean(b.Target)) {
				lines = append(lines, b.String())
			}
		}
		h.found("doc-links", "a doc points at something that is not there", lines)
	}
	if orphans {
		var lines []string
		gone := removedWords(diff)
		for _, o := range tree.Orphans(t, cfg.Kept()).Orphans {
			if o.Why < tree.OnlyHere && (slices.Contains(files, o.File) || gone[stem(o.File)]) {
				lines = append(lines, o.File)
			}
		}
		h.found("orphans", "nobody uses these after this branch: use them, delete them, or see `repokit orphans`", lines)
	}
	return nil
}

func (h Hook) found(rule, why string, lines []string) {
	if len(lines) == 0 {
		h.ok(rule)
		return
	}
	h.note(rule, why, lines)
}

func stem(file string) string {
	base, _, _ := strings.Cut(path.Base(file), ".")
	return base
}

var namePart = regexp.MustCompile(`[\w-]+`)

// removedWords are the words of the deleted lines: an import that is gone names its file.
func removedWords(diff string) map[string]bool {
	words := map[string]bool{}
	for l := range strings.SplitSeq(diff, "\n") {
		if strings.HasPrefix(l, "-") && !strings.HasPrefix(l, "---") {
			for _, w := range namePart.FindAllString(l, -1) {
				words[w] = true
			}
		}
	}
	return words
}
