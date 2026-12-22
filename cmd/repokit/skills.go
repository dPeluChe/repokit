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
	ok := true
	if update {
		moved := false
		for _, c := range r.Clones {
			news, fine := updateClone(home, r, c)
			moved, ok = moved || news, ok && fine
		}
		if moved {
			if r, err = skills.Read(home); err != nil {
				return err
			}
		}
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
	ok = ok && len(r.Broken) == 0
	for _, b := range r.Broken {
		fmt.Println("FAIL  " + short(home, b))
	}
	for _, c := range r.Clones {
		ok = checkClone(home, c) && ok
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
	if !ok {
		return hooks.ErrBlocked
	}
	return nil
}

// updateClone says whether the clone moved, and whether all went well.
func updateClone(home string, r *skills.Report, c *skills.Clone) (moved, ok bool) {
	s, err := c.State()
	if err != nil || s.Behind == 0 {
		return false, true // checkClone tells the rest
	}
	linked, failed, err := c.Update(r.Folders, s)
	if err != nil {
		fmt.Printf("FAIL  %s was not updated: %v\n", c.Name, err)
		return false, false
	}
	fmt.Printf("ok    %s  %d new commits\n", c.Name, s.Behind)
	for _, l := range linked {
		fmt.Println("ok    new skill linked: " + short(home, l))
	}
	for _, f := range failed {
		fmt.Println("FAIL  new skill not linked: " + short(home, f))
	}
	return true, len(failed) == 0
}

func checkClone(home string, c *skills.Clone) bool {
	from := fmt.Sprintf("%s (%s)", c.Name, short(home, c.Root))
	s, err := c.State()
	if err != nil {
		fmt.Printf("FAIL  %s  %v\n", from, err)
		return false
	}
	away := s.Main != "" && s.Branch != s.Main
	if away {
		fmt.Printf("FAIL  %s is on %s, and that is what every agent loads: go back to %s\n", from, s.On(), s.Main)
	}
	if s.Behind > 0 {
		fmt.Printf("FAIL  %s is %d commits behind: `repokit skills --update`\n", from, s.Behind)
	}
	if s.Unknown != "" {
		fmt.Printf("note  %s may be old, %s\n", from, s.Unknown)
	}
	if s.Changed > 0 {
		fmt.Printf("note  %s has %d files with changes nobody committed, and agents already load them\n", from, s.Changed)
	}
	if away || s.Behind > 0 {
		return false
	}
	if s.Unknown == "" {
		fmt.Printf("ok    %s  %d skills in use, up to date\n", from, len(c.Skills))
	}
	return true
}

func short(home, text string) string { return strings.ReplaceAll(text, home+"/", "~/") }
