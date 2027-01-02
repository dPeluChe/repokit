package hooks

import (
	"slices"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/tree"
)

// whole compares the entire repo with how it was at the fork, and says only what this branch
// broke: a doc that points at nothing, a file that nobody uses any more.
func (h Hook) whole(cfg *config.Config, fork string, files []string) error {
	links, orphans := cfg.Enabled("doc-links"), cfg.Enabled("orphans")
	if !links && !orphans {
		return nil
	}
	now, err := tree.Read(h.Root)
	if err != nil {
		return err
	}
	changed, err := gitx.Files(h.Root, "diff", "--no-renames", "--name-only", "-z", fork)
	if err != nil {
		return err
	}
	before, err := now.Before(fork, unique(append(changed, files...)))
	if err != nil {
		return err
	}
	if links {
		h.found("doc-links", "a doc points at something that is not there", newLinks(before, now, cfg.Away()))
	}
	if orphans {
		h.found("orphans", "nobody uses these after this branch: use them, delete them, or see `repokit orphans`", newOrphans(before, now, cfg.Kept()))
	}
	return nil
}

func newLinks(before, now *tree.Tree, away []string) (lines []string) {
	found, _ := tree.Docs(now, away...)
	if len(found) == 0 {
		return nil
	}
	old := map[string]bool{}
	were, _ := tree.Docs(before, away...)
	for _, b := range were {
		old[b.File+"\n"+b.Target] = true
	}
	found = slices.DeleteFunc(found, func(b tree.Broken) bool {
		// a path or a command in the text can be a plan: it counts only when it was here
		return old[b.File+"\n"+b.Target] || b.Kind != tree.Link && !before.Had(b)
	})
	for _, b := range now.Unbuilt(found) {
		lines = append(lines, b.String())
	}
	return lines
}

func newOrphans(before, now *tree.Tree, keep []string) (lines []string) {
	found := tree.Orphans(now, keep).Orphans
	if len(found) == 0 {
		return nil
	}
	old := map[string]bool{}
	for _, o := range tree.Orphans(before, keep).Orphans {
		old[o.File] = true
	}
	for _, o := range found {
		if o.Why != tree.InFolder && !old[o.File] {
			lines = append(lines, o.File)
		}
	}
	slices.Sort(lines)
	return lines
}

func (h Hook) found(rule, why string, lines []string) {
	if len(lines) == 0 {
		h.ok(rule)
		return
	}
	if slices.Contains(h.report.blocking, rule) {
		h.report.stopped = true
		h.block(rule, why, lines)
		return
	}
	h.note(rule, why, lines)
}
