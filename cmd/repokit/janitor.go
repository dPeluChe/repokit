package main

import (
	"fmt"
	"os"
	"slices"

	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/janitor"
	"github.com/dPeluChe/repokit/internal/report"
)

var fates = []string{
	janitor.Done:   "Their work is in the main branch",
	janitor.Decide: "Decide each one: deleting it could lose something",
	janitor.Stays:  "In use, they stay",
}

func clearBranches(root string, all, apply bool) error {
	r, err := janitor.Read(root)
	if err != nil {
		return err
	}
	fmt.Printf("repokit janitor  %d branches and %d extra worktrees, compared with %s\n", r.Branches, r.Trees, r.Base)
	if r.Note != "" {
		fmt.Println("note  " + r.Note)
	}
	if len(r.Items) == 0 {
		fmt.Println("ok    nothing to clean")
		return nil
	}
	branches, folders, gone := 0, []string{}, false
	for fate, title := range fates {
		var lines []string
		for _, i := range r.Items {
			if int(i.Fate) != fate {
				continue
			}
			lines = append(lines, line(i))
			switch {
			case i.Fate != janitor.Done:
			case i.Gone:
				gone = true
			case i.Folder != "":
				folders = append(folders, "git worktree remove "+gitx.Quote(i.Folder))
			default:
				branches++
			}
		}
		if len(lines) == 0 {
			continue
		}
		slices.Sort(lines)
		most := maxSome
		if all {
			most = len(lines)
		}
		fmt.Printf("\n%s (%d)\n", title, len(lines))
		report.List(os.Stdout, lines, most)
	}
	if branches+len(folders) > 0 || gone {
		fmt.Println()
	}
	if gone {
		folders = append(folders, "git worktree prune   # forgets the folders that are gone")
	}
	if len(folders) > 0 {
		fmt.Println("These worktrees can go, with the files that git ignores in them. Their branches show up in the next run:")
		report.List(os.Stdout, folders, len(folders))
	}
	if branches == 0 {
		return nil
	}
	if !apply {
		fmt.Printf("Nothing changed. `repokit janitor --apply` deletes the %d branches whose work is in the main branch, only in this clone\n", branches)
		return nil
	}
	n, undo, failed, err := janitor.Delete(root, r.Items)
	if err != nil {
		return err
	}
	fmt.Printf("deleted %d branches. To bring one back, its line is in %s\n", n, undo)
	if len(failed) > 0 {
		fmt.Printf("%d could not be deleted:\n", len(failed))
		report.List(os.Stdout, failed, len(failed))
	}
	return nil
}

func line(i janitor.Item) string {
	name := i.Branch
	if i.Folder != "" {
		name = "worktree " + i.Folder
		if i.Branch != "" {
			name += " (" + i.Branch + ")"
		}
	}
	return fmt.Sprintf("%s  %s, last commit %s", name, i.Why, janitor.Ago(i.Days))
}
