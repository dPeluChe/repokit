package main

import (
	"fmt"
	"os"
	"slices"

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
	if len(r.Items)+len(r.Remote) == 0 {
		fmt.Println("ok    nothing to clean")
		return nil
	}
	for fate, title := range fates {
		var lines []string
		for _, i := range r.Items {
			if int(i.Fate) == fate {
				lines = append(lines, line(i))
			}
		}
		if len(lines) > 0 {
			slices.Sort(lines)
			group(title, len(lines), lines, all)
		}
	}
	if folders := r.Commands(); len(folders) > 0 {
		fmt.Println("\nThese worktrees can go, with the files that git ignores in them. If one has a branch, it shows up in the next run:")
		report.List(os.Stdout, folders, len(folders))
	}
	if len(r.Remote) > 0 {
		group("Left on GitHub, and their PR is merged. repokit never deletes them: a person runs or approves these", len(r.Remote), r.Remote, all)
	}
	some := r.Deletable()
	if len(some) == 0 {
		return nil
	}
	if !apply {
		fmt.Printf("\nNothing changed. `repokit janitor --apply` deletes, only in this clone, the branches whose work is in the main branch: %d\n", len(some))
		return nil
	}
	undo, failed, err := janitor.Delete(root, some)
	if err != nil {
		return err
	}
	fmt.Printf("\nDeleted branches: %d. To bring one back, its line is in %s\n", len(some)-len(failed), undo)
	if len(failed) > 0 {
		fmt.Printf("Not deleted: %d\n", len(failed))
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
