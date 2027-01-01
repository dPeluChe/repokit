package main

import (
	"fmt"
	"os"
	"slices"

	"github.com/dPeluChe/repokit/internal/janitor"
	"github.com/dPeluChe/repokit/internal/leftovers"
	"github.com/dPeluChe/repokit/internal/report"
)

var fates = []string{
	janitor.Done:   "Their work is in the main branch",
	janitor.Decide: "Decide each one: deleting it could lose something",
	janitor.Stays:  "In use, they stay",
}

func sweep(root string, all, apply bool) error {
	r, err := janitor.Read(root)
	if err != nil {
		return err
	}
	fmt.Printf("repokit janitor  %d branches and %d extra worktrees, compared with %s\n", r.Branches, r.Trees, r.Base)
	if r.Note != "" {
		fmt.Println("note  " + r.Note)
	}
	found := len(r.Items)+len(r.Remote) > 0
	showBranches(r, all)
	if some := r.Deletable(); apply && len(some) > 0 {
		return deleteBranches(root, some)
	}
	repo, err := leftovers.Open(root)
	if err != nil {
		return err
	}
	docker := readDocker()
	sessions := leftovers.ReadSessions([]leftovers.Repo{repo})
	left, err := look(repo, docker, sessions)
	if err != nil {
		return err
	}
	if found = left.show(all) || found; !found {
		fmt.Println("ok    nothing of this repo to clean")
	}
	showNobody(docker, sessions, false, all)
	if n := len(r.Deletable()); n > 0 {
		fmt.Printf("\nNothing changed. `repokit janitor --apply` deletes, only in this clone, the branches whose work is in the main branch: %d\n", n)
	}
	return nil
}

func showBranches(r janitor.Report, all bool) {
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
		group("Left on GitHub, and their work is in the main branch. repokit never deletes them: a person runs or approves these", len(r.Remote), r.Remote, all)
	}
}

func deleteBranches(root string, some []janitor.Item) error {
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

// left is what a repo has outside git.
type left struct {
	own, maybe, builds, sessions, forgotten []leftovers.Thing
	causes                                  []string
}

func look(r leftovers.Repo, d *leftovers.Docker, s leftovers.Sessions) (l left, err error) {
	if d != nil {
		l.own, l.maybe, l.causes = d.Of(r)
	}
	l.sessions, l.forgotten = s.Of(r), r.Forgotten()
	l.builds, err = r.Builds()
	return l, err
}

// readDocker is nil when it could not be read, and then it says so.
func readDocker() *leftovers.Docker {
	d, err := leftovers.ReadDocker()
	if err != nil {
		fmt.Printf("note  Docker was not checked: %s\n", err)
	}
	return d
}

func (l left) show(all bool) bool {
	things("Docker of this repo, stopped. repokit never deletes it: a person runs or approves each one", l.own, all)
	things("Docker that looks like it is of this repo, and nothing proves it: look before you delete, since a volume does not come back", l.maybe, all)
	things("Folders that a build or an install makes again", l.builds, all)
	things("Worktrees of agents that git no longer knows, so it cannot tell what was changed in them: look before you delete", l.forgotten, all)
	things("Temporary folders of agents", l.sessions, all)
	for _, c := range l.causes {
		fmt.Println("\nnote  " + c)
	}
	return len(l.own)+len(l.maybe)+len(l.builds)+len(l.sessions)+len(l.forgotten) > 0
}

func things(title string, some []leftovers.Thing, all bool) {
	if len(some) == 0 {
		return
	}
	lines := make([]string, len(some))
	for i, t := range some {
		lines[i] = t.String()
	}
	group(title+", "+leftovers.Human(leftovers.Total(some)), len(some), lines, all)
}

// showNobody is what has no owner: it can be of any project on this machine.
func showNobody(d *leftovers.Docker, s leftovers.Sessions, everyRepo, all bool) {
	if d != nil {
		things("Docker that nothing runs on and no repo here claims: find out whose it is first", d.Loose(everyRepo), all)
	}
	things("Temporary folders of agents, and nothing in them says of which repo", s.Nobody, all)
}
