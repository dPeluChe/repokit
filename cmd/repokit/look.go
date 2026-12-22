package main

import (
	"errors"
	"fmt"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/feedback"
	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/hooks"
	"github.com/dPeluChe/repokit/internal/secrets"
	"github.com/dPeluChe/repokit/internal/tree"
)

func docs(root string) error {
	t, err := tree.Read(root)
	if err != nil {
		return err
	}
	var broken, notes []string
	for _, b := range tree.Docs(t) {
		if b.Note {
			notes = append(notes, b.String())
		} else {
			broken = append(broken, b.String())
		}
	}
	if len(notes) > 0 {
		fmt.Printf("note  %d paths in the text of a doc are not here: an old name, a plan, or another repo\n", len(notes))
		some(notes, false)
	}
	if len(broken) == 0 {
		fmt.Println("repokit ok: every link and command in the docs is there")
		return nil
	}
	fmt.Printf("FAIL docs  %d links or commands point at something that is not there\n", len(broken))
	some(broken, true)
	return hooks.ErrBlocked
}

const maxSome = 20

func some(lines []string, all bool) {
	for i, l := range lines {
		if i == maxSome && !all {
			fmt.Printf("  ... %d more\n", len(lines)-i)
			return
		}
		fmt.Println("  " + l)
	}
}

var whyOrphan = []string{
	tree.Nobody:   "Nobody names them",
	tree.NotCode:  "Code that only a test or a doc names",
	tree.OnlyHere: "Only another file of this list names them",
	tree.InFolder: "Nobody names them, but something reads or describes their whole folder: weak",
}

const howToDecide = `
These are candidates: repokit reads names, it does not run the project. For each one:
  1. Search for the name without its extension, and for code that builds the path from parts.
  2. Ask git why it exists: git log --follow -- <file>
  3. Delete it, use it, or link it from the doc that should name it. If something outside the
     repo loads it, add it to ` + "`keep`" + ` in .repokit.yml. When in doubt, ask the person: do not delete.
`

func orphans(root string, all bool) error {
	cfg, err := config.Load(root, version)
	if err != nil {
		return err
	}
	t, err := tree.Read(root)
	if err != nil {
		return err
	}
	r := tree.Orphans(t, cfg.Kept())
	fmt.Printf("repokit orphans  %d files read\n", r.Files)
	for _, ext := range slices.Sorted(maps.Keys(r.Unknown)) {
		fmt.Printf("note  %d %s files were not judged: their compiler takes whole folders\n", r.Unknown[ext], ext)
	}
	if len(r.Orphans) == 0 {
		fmt.Println("ok    somebody names every file")
		return nil
	}
	for why, title := range whyOrphan {
		found := slices.DeleteFunc(slices.Clone(r.Orphans), func(o tree.Orphan) bool { return int(o.Why) != why })
		if len(found) > 0 {
			fmt.Printf("\n%s (%d)\n", title, len(found))
			some(describe(root, found, all), all)
		}
	}
	fmt.Print(howToDecide)
	return nil
}

const together = 6

// describe puts many files of one folder in one line: they were born, and will go, together.
func describe(root string, found []tree.Orphan, all bool) (lines []string) {
	in := map[string]int{}
	for _, o := range found {
		in[path.Dir(o.File)]++
	}
	var each []tree.Orphan
	var names []string
	for _, o := range found {
		if dir := path.Dir(o.File); all || in[dir] < together {
			each, names = append(each, o), append(names, o.File)
		} else if in[dir] > 0 && !slices.ContainsFunc(lines, func(l string) bool { return strings.HasPrefix(l, dir+"/  ") }) {
			lines = append(lines, fmt.Sprintf("%s/  %d files, such as %s", dir, in[dir], path.Base(o.File)))
		}
	}
	days := tree.LastCommits(root, names)
	for _, o := range each {
		l := o.File
		if o.Lines > 0 {
			l += fmt.Sprintf("  %d lines", o.Lines)
		}
		if day := days[o.File]; day != "" {
			l += "  last commit " + day
		} else {
			l += "  not committed yet"
		}
		if o.By != "" {
			l += "  <- " + o.By
		}
		lines = append(lines, l)
	}
	return lines
}

func giveFeedback(args []string) error {
	if len(args) == 0 {
		return errors.New("say it in one text: repokit feedback \"what happened, and what you expected\". `repokit feedback list` shows what is saved")
	}
	switch {
	case args[0] == "list" && (len(args) == 1 || len(args) == 2 && args[1] == "--all"):
		return listFeedback(len(args) == 2)
	case args[0] == "done" && len(args) == 2:
		id, err := strconv.Atoi(args[1])
		all, readErr := feedback.All()
		if readErr != nil {
			return readErr
		}
		if err != nil || id < 1 || id > len(all) {
			return fmt.Errorf("there is no feedback number %s", args[1])
		}
		_, err = feedback.Add(feedback.Entry{When: now(), Done: id})
		return err
	case len(args) > 1:
		return errors.New("put the text in quotes: repokit feedback \"...\"")
	}
	e := feedback.Entry{When: now(), Version: version, Text: strings.TrimSpace(args[0])}
	if e.Text == "" || strings.HasPrefix(e.Text, "-") || !strings.Contains(e.Text, " ") {
		return fmt.Errorf("%q does not say much: write what happened and what you expected", args[0])
	}
	if root, err := gitx.Root("."); err == nil {
		e.Repo, e.Blocked = filepath.Base(root), feedback.LastBlock(root)
	}
	if rule, err := secrets.Text("feedback.txt", e.Text); err != nil {
		return err
	} else if rule != "" {
		return fmt.Errorf("the text has a possible secret (%s): take it out and try again", rule)
	}
	if rule, err := secrets.Text("feedback.txt", e.Blocked); err != nil || rule != "" {
		e.Blocked = ""
	}
	id, err := feedback.Add(e)
	if err != nil {
		return err
	}
	fmt.Printf("Saved as number %d on this machine; it is not sent anywhere\n", id)
	return nil
}

func now() string { return time.Now().Format("2006-01-02 15:04:05") }

func listFeedback(all bool) error {
	entries, err := feedback.All()
	if err != nil {
		return err
	}
	open := 0
	for _, e := range entries {
		if e.Closed != "" && !all {
			continue
		}
		state := ""
		if e.Closed != "" {
			state = "  done " + e.Closed
		} else {
			open++
		}
		fmt.Printf("%d  %s  %s  repokit %s%s\n   %s\n", e.ID, e.When, e.Repo, e.Version, state, strings.ReplaceAll(e.Text, "\n", "\n   "))
		if e.Blocked != "" {
			fmt.Printf("   it had just stopped this:\n     %s\n", strings.ReplaceAll(e.Blocked, "\n", "\n     "))
		}
	}
	file, _ := feedback.File()
	fmt.Printf("%d open. Close one with `repokit feedback done <number>`. File: %s\n", open, file)
	return nil
}
