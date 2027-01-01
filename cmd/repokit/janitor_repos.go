package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/janitor"
	"github.com/dPeluChe/repokit/internal/leftovers"
)

// swept is a repo of a workspace, in numbers.
type swept struct {
	name                            string
	branches, decide, trees, remote int
	builds, docker, sessions        int64
	err                             error
}

func (s swept) size() int64 { return s.builds + s.docker + s.sessions }

func (s swept) String() string {
	var parts []string
	for _, p := range []struct {
		n    int
		what string
	}{{s.branches, "branches in main"}, {s.trees, "worktrees in main"}, {s.decide, "to decide"}, {s.remote, "merged on GitHub"}} {
		if p.n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", p.n, p.what))
		}
	}
	for _, p := range []struct {
		n    int64
		what string
	}{{s.builds, "builds"}, {s.docker, "Docker"}, {s.sessions, "agent folders"}} {
		if p.n > 0 {
			parts = append(parts, p.what+" "+leftovers.Human(p.n))
		}
	}
	if s.err != nil {
		parts = append(parts, "its branches could not be read: "+s.err.Error())
	}
	return strings.Join(parts, ", ")
}

// sweepRepos is one line for each repo under a folder, and one total.
func sweepRepos(dir string, all bool) error {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return err
	}
	var repos []leftovers.Repo
	for _, root := range gitx.Below(dir, 3) {
		if gitx.MainClone(root) != root {
			continue // a worktree comes with its clone
		}
		r, err := leftovers.Open(root)
		if err != nil {
			return fmt.Errorf("%s: %w", root, err)
		}
		repos = append(repos, r)
	}
	if len(repos) == 0 {
		return errors.New("no git repo in " + dir)
	}
	fmt.Printf("repokit janitor  %d repos in %s\n", len(repos), dir)
	docker := readDocker()
	sessions := leftovers.ReadSessions(repos)
	rows := make([]swept, len(repos))
	var causes []string
	for i, r := range repos { // one at a time: each repo marks the Docker that it claims
		l, err := look(r, docker, sessions)
		if err != nil {
			return fmt.Errorf("%s: %w", r.Root, err)
		}
		name, err := filepath.Rel(dir, r.Root)
		if err != nil {
			return err
		}
		rows[i] = swept{name: name, builds: leftovers.Total(l.builds), docker: leftovers.Total(l.own, l.maybe), sessions: leftovers.Total(l.sessions)}
		causes = append(causes, l.causes...)
	}
	var wg sync.WaitGroup
	turns := make(chan struct{}, 6) // each one asks GitHub
	unread := make([]int, len(repos))
	for i, r := range repos {
		wg.Go(func() {
			turns <- struct{}{}
			defer func() { <-turns }()
			unread[i] = rows[i].read(r.Root)
		})
	}
	wg.Wait()
	showRows(rows, all)
	for _, c := range causes {
		fmt.Println("note  " + c)
	}
	if n := sum(unread); n > 0 {
		fmt.Printf("note  the pull requests could not be read, or not all of them, in %d of %d repos (`gh auth status`): a branch merged with a squash may not be recognized there\n", n, len(repos))
	}
	showNobody(docker, sessions, true, all)
	fmt.Println("\nNothing changed. `repokit janitor` in one of them says each thing by its name, and how to delete it")
	return nil
}

// read counts the branches, and returns 1 when GitHub did not answer.
func (s *swept) read(root string) int {
	r, err := janitor.Read(root)
	s.err, s.remote = err, len(r.Remote)
	for _, i := range r.Items {
		switch {
		case i.Fate == janitor.Decide:
			s.decide++
		case i.Fate == janitor.Done && i.Folder != "":
			s.trees++
		case i.Fate == janitor.Done:
			s.branches++
		}
	}
	if r.Note != "" {
		return 1
	}
	return 0
}

func showRows(rows []swept, all bool) {
	total, wide := swept{}, 0
	rows = slices.DeleteFunc(rows, func(s swept) bool { return s.String() == "" })
	for _, s := range rows {
		wide = max(wide, len(s.name))
		total.branches, total.decide = total.branches+s.branches, total.decide+s.decide
		total.trees, total.remote = total.trees+s.trees, total.remote+s.remote
		total.builds, total.docker, total.sessions = total.builds+s.builds, total.docker+s.docker, total.sessions+s.sessions
	}
	if len(rows) == 0 {
		fmt.Println("ok    nothing of these repos to clean")
		return
	}
	slices.SortStableFunc(rows, func(a, b swept) int { return int(min(max(b.size()-a.size(), -1), 1)) })
	lines := make([]string, len(rows))
	for i, s := range rows {
		lines[i] = fmt.Sprintf("%8s  %-*s  %s", leftovers.Human(s.size()), wide, s.name, s)
	}
	group("With something to clean, the largest first", len(rows), lines, all)
	fmt.Printf("  total: %s, %s\n", leftovers.Human(total.size()), total)
}

func sum(ns []int) (total int) {
	for _, n := range ns {
		total += n
	}
	return total
}
