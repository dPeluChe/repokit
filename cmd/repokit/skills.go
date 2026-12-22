package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/dPeluChe/repokit/internal/hooks"
	"github.com/dPeluChe/repokit/internal/skills"
)

const noSkills = `No agent has skills on this machine. To add a set, for example:
  npx skills add dPeluChe/skills -g
or clone a repo of skills and link each one:
  ln -s <clone>/skills/<name> ~/.claude/skills/     Claude Code
  ln -s <clone>/skills/<name> ~/.agents/skills/     Codex, opencode, Cursor, Gemini
`

func checkSkills(update bool) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	r, err := skills.Read(home)
	if err != nil {
		return err
	}
	total := 0
	for _, f := range r.Folders {
		total += len(f.Skills)
	}
	if total+len(r.Broken) == 0 {
		fmt.Print(noSkills)
		return nil
	}
	for _, f := range r.Folders {
		if len(f.Skills) > 0 {
			fmt.Printf("ok    %-11s  %d skills in %s\n", f.Agent, len(f.Skills), short(home, f.Dir))
		}
	}
	failed := false
	fail := func(format string, a ...any) {
		failed = true
		fmt.Printf("FAIL  "+format+"\n", a...)
	}
	for _, b := range r.Broken {
		fail("%s", short(home, b))
	}
	for _, c := range r.Clones {
		s, err := c.State()
		if err != nil {
			fail("%s  %v", c.Name, err)
			continue
		}
		from := fmt.Sprintf("%s (%s)", c.Name, short(home, c.Root))
		if update && s.Behind > 0 {
			linked, err := c.Update(r.Folders, s)
			if err != nil {
				fail("%s was not updated: %v", from, err)
				continue
			}
			fmt.Printf("ok    %s  %d new commits\n", from, s.Behind)
			for _, l := range linked {
				fmt.Println("ok    new skill linked: " + short(home, l))
			}
			s.Behind = 0
		}
		fine := s.Unknown == ""
		if s.Main != "" && s.Branch != s.Main {
			fine = false
			fail("%s is on %s, and that is what every agent loads: go back to %s", from, orNone(s.Branch), s.Main)
		}
		if s.Behind > 0 {
			fine = false
			fail("%s is %d commits behind: `repokit skills --update`", from, s.Behind)
		}
		if s.Unknown != "" {
			fmt.Printf("note  %s may be old, %s\n", from, s.Unknown)
		}
		if s.Changed > 0 {
			fmt.Printf("note  %s has %d files with changes nobody committed, and agents already load them\n", from, s.Changed)
		}
		if fine {
			fmt.Printf("ok    %s  %d skills in use, up to date\n", from, len(c.Skills))
		}
	}
	for _, n := range r.Notes {
		fmt.Println("note  " + short(home, n))
	}
	if r.Copies > 0 {
		fmt.Printf("note  %d skills are copies, so nothing here says if they are old", r.Copies)
		if r.Lock > 0 {
			fmt.Printf("; `npx skills update -g` brings the latest of %d", r.Lock)
		}
		fmt.Println()
	}
	if failed {
		return hooks.ErrBlocked
	}
	return nil
}

func orNone(branch string) string {
	if branch == "" {
		return "a commit without a branch"
	}
	return branch
}

func short(home, text string) string { return strings.ReplaceAll(text, home+"/", "~/") }
