package main

import (
	"fmt"
	"maps"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/hooks"
	"github.com/dPeluChe/repokit/internal/report"
	"github.com/dPeluChe/repokit/internal/rules"
	"github.com/dPeluChe/repokit/internal/tree"
)

// size reads the whole repo: the gate looks only at what a branch made longer.
func size(root, over string) error {
	cfg, err := config.Load(root, version)
	if err != nil {
		return err
	}
	n := cfg.FileLines()
	if over != "" {
		if n, err = strconv.Atoi(over); err != nil || n < 1 {
			return fmt.Errorf("%q is not a number of lines: `repokit size 400`", over)
		}
	}
	files, err := tree.Own(root)
	if err != nil {
		return err
	}
	long := rules.Long(root, files, n)
	fmt.Printf("repokit size  %d files with more than %d lines of code; comments and blank lines are not counted\n", len(long), n)
	report.List(os.Stdout, long, len(long))
	return nil
}

func docs(root string) error {
	cfg, err := config.Load(root, version)
	if err != nil {
		return err
	}
	t, err := tree.Read(root)
	if err != nil {
		return err
	}
	all, seen := tree.Docs(t, cfg.Away()...)
	all = t.Unbuilt(all)
	fmt.Printf("repokit docs  looked up %d links, %d paths and %d commands of %d docs\n", seen.Of[tree.Link], seen.Of[tree.Path], seen.Of[tree.Command], seen.Docs)
	if seen.Of == [3]int{} {
		fmt.Println("nothing was checked: no doc here has a link, a path or a command to look up. In a workspace, run it inside each repo")
		return nil
	}
	found := map[tree.Kind][]string{}
	var toAgents []string
	for _, b := range all {
		if b.Kind != tree.Link && t.Elsewhere(b) {
			continue
		}
		if b.Kind != tree.Link && agentFile.MatchString(b.File) {
			toAgents = append(toAgents, b.String())
			continue
		}
		found[b.Kind] = append(found[b.Kind], b.String())
	}
	if len(toAgents) > 0 {
		fmt.Printf("note  %d paths or commands in the instructions for agents are not here: an agent follows them to the letter, so fix them, unless the text is a warning or a plan\n", len(toAgents))
		report.List(os.Stdout, toAgents, maxSome)
	}
	for _, kind := range []tree.Kind{tree.Command, tree.Path} {
		if lines := found[kind]; len(lines) > 0 {
			fmt.Printf("note  %d %ss in the text of a doc are not here: an old name, a plan, or another repo\n", len(lines), kind)
			report.List(os.Stdout, lines, maxSome)
		}
	}
	broken := found[tree.Link]
	if len(broken) == 0 {
		fmt.Println("repokit ok: every link in the docs is there")
		return nil
	}
	fmt.Printf("FAIL docs  %d links point at something that is not there\n", len(broken))
	report.List(os.Stdout, broken, len(broken))
	fmt.Println("If a doc here is generated and only quotes others, give it `linguist-generated` in .gitattributes: it is not looked up")
	return hooks.ErrBlocked
}

const maxSome = 20

var agentFile = regexp.MustCompile(`(^|/)(CLAUDE|AGENTS|GEMINI)(\.local)?\.md$`)

// group prints one part of a list; a line can stand for several of the n.
func group(title string, n int, lines []string, all bool) {
	most := maxSome
	if all {
		most = len(lines)
	}
	fmt.Printf("\n%s (%d)\n", title, n)
	report.List(os.Stdout, lines, most)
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
	if cfg.Enabled("data-files") {
		tracked, err := gitx.Files(root, "ls-files", "-z")
		if err != nil {
			return err
		}
		if data := rules.DataFiles(root, tracked, nil); len(data) > 0 {
			group("Archives, databases and backups in git: check that none has data of real people; what git had once stays in its history", len(data), data, all)
		}
	}
	if len(r.Orphans) == 0 {
		fmt.Println("ok    somebody names every file")
		return nil
	}
	var pages []tree.Orphan
	r.Orphans = slices.DeleteFunc(r.Orphans, func(o tree.Orphan) bool {
		if o.IsPage() {
			pages = append(pages, o)
		}
		return o.IsPage()
	})
	var files []string
	for _, o := range r.Orphans {
		files = append(files, o.File)
	}
	days := tree.LastCommits(root, files)
	for why, title := range whyOrphan {
		found := slices.DeleteFunc(slices.Clone(r.Orphans), func(o tree.Orphan) bool { return int(o.Why) != why })
		if len(found) > 0 {
			group(title, len(found), describe(found, days, all), all)
		}
	}
	if len(pages) > 0 {
		group("Docs that no other doc links: people may read them by folder, so this is not about dead code", len(pages), byFolder(pages, all), all)
	}
	if len(r.Orphans) == 0 {
		fmt.Println("\nok    somebody names every other file")
		return nil
	}
	fmt.Print(howToDecide)
	return nil
}

// byFolder is one line for each folder, or for each file with all.
func byFolder(found []tree.Orphan, all bool) (lines []string) {
	in := map[string]int{}
	for _, o := range found {
		in[path.Dir(o.File)]++
		if all {
			lines = append(lines, o.File)
		}
	}
	if all {
		return lines
	}
	for _, dir := range slices.Sorted(maps.Keys(in)) {
		lines = append(lines, fmt.Sprintf("%s/  %d", dir, in[dir]))
	}
	return lines
}

const together = 6

// describe puts many files of one folder in one line: they were born, and will go, together.
func describe(found []tree.Orphan, days map[string]string, all bool) (lines []string) {
	in := map[string]int{}
	for _, o := range found {
		in[path.Dir(o.File)]++
	}
	var each []tree.Orphan
	folded := map[string]bool{}
	for _, o := range found {
		if dir := path.Dir(o.File); all || in[dir] < together {
			each = append(each, o)
		} else if !folded[dir] {
			folded[dir] = true
			lines = append(lines, fmt.Sprintf("%s/  %d files, such as %s", dir, in[dir], path.Base(o.File)))
		}
	}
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
