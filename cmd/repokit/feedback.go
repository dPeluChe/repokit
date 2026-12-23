package main

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/dPeluChe/repokit/internal/feedback"
	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/skills"
)

const howFeedback = "`repokit feedback \"what happened, and what you expected\"`; for a skill, `repokit feedback --skill <name> \"...\"`. `repokit feedback list` shows what is open"

func giveFeedback(args []string) error {
	if len(args) == 0 {
		return errors.New("say it in one text: " + howFeedback)
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "list":
		names := slices.DeleteFunc(slices.Clone(rest), func(a string) bool { return a == "--all" })
		if len(names) > 1 {
			return errors.New("list takes one name: `repokit feedback list [skill or repo] [--all]`")
		}
		return listFeedback(strings.Join(names, ""), len(names) < len(rest))
	case "show":
		if len(rest) != 1 {
			return errors.New("say which one: `repokit feedback show <number>`")
		}
		return showFeedback(rest[0])
	case "reply", "done":
		if len(rest) != 2 {
			return fmt.Errorf("say which one and what to tell who reported it: `repokit feedback %s <number> \"...\"`", cmd)
		}
		return answer(cmd == "done", rest[0], rest[1])
	}
	skill := ""
	if cmd == "--skill" {
		if len(rest) != 2 {
			return errors.New("name the skill and put the text in quotes: `repokit feedback --skill <name> \"...\"`")
		}
		skill, args = rest[0], rest[1:]
	}
	if len(args) > 1 {
		return errors.New("put the text in quotes: " + howFeedback)
	}
	e, err := entry(args[0])
	if err != nil {
		return err
	}
	if skill == "" {
		e.Blocked = feedback.LastBlock(".")
	} else if err := aboutSkill(&e, skill); err != nil {
		return err
	}
	id, err := feedback.Add(e)
	if err != nil {
		return err
	}
	fmt.Printf("Saved as number %d on this machine; it is not sent anywhere\n", id)
	if e.Blocked != "" {
		command, _, _ := strings.Cut(e.Blocked, "\n")
		fmt.Printf("With it goes what `%s` had just stopped here\n", command)
		feedback.Forget(".", command)
	}
	if e.Skill != "" && e.Keeper == "" {
		fmt.Printf("%s is a copy, so no repo will be told: tell the person\n", e.Skill)
	}
	if feedback.Clone(".") == "" {
		fmt.Printf("Nothing here will say when there is an answer: look with `repokit feedback show %d`\n", id)
	} else {
		fmt.Println("A session in this repo will say when there is an answer")
	}
	return nil
}

func entry(text string) (feedback.Entry, error) {
	e := feedback.Entry{Version: version, Text: strings.TrimSpace(text)}
	if e.Text == "" || strings.HasPrefix(e.Text, "-") || !strings.Contains(e.Text, " ") {
		return e, fmt.Errorf("%q does not say much: write what happened and what you expected", text)
	}
	return e, nil
}

func aboutSkill(e *feedback.Entry, name string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	r, err := skills.Read(home)
	if err != nil {
		return err
	}
	clone, ok := r.Find(name)
	if !ok {
		return fmt.Errorf("no agent of this machine has a skill named %q; `repokit skills` checks them", name)
	}
	e.Skill, e.Version = name, ""
	if clone != nil {
		e.Keeper = clone.Name
		e.Version, _ = gitx.Run(clone.Root, "rev-parse", "--short", "HEAD")
	}
	return nil
}

func thread(number string) (*feedback.Thread, error) {
	all, err := feedback.All()
	if err != nil {
		return nil, err
	}
	id, err := strconv.Atoi(number)
	if err != nil || id < 1 || id > len(all) {
		return nil, fmt.Errorf("there is no feedback number %s", number)
	}
	return all[id-1], nil
}

func answer(done bool, number, text string) error {
	t, err := thread(number)
	if err != nil {
		return err
	}
	e, err := entry(text)
	if err != nil {
		return err
	}
	if done {
		e.Done = t.ID
	} else {
		e.To = t.ID
	}
	if _, err := feedback.Add(e); err != nil {
		return err
	}
	if t.Clone == "" || t.Clone == feedback.Clone(".") {
		fmt.Printf("Saved in number %d\n", t.ID)
	} else {
		fmt.Printf("Saved in number %d; the next session in %s will be told\n", t.ID, t.Repo)
	}
	return nil
}

func listFeedback(about string, all bool) error {
	threads, err := feedback.All()
	if err != nil {
		return err
	}
	open := 0
	for _, t := range threads {
		if about != "" && !t.In(about) || t.Closed != "" && !all {
			continue
		}
		if t.Closed == "" {
			open++
		}
		printThread(t)
	}
	file, _ := feedback.File()
	fmt.Printf("%d open. Answer with `repokit feedback reply <number> \"...\"`; close with `repokit feedback done <number> \"what changed, or why not\"`. File: %s\n", open, file)
	return nil
}

func showFeedback(number string) error {
	t, err := thread(number)
	if err != nil {
		return err
	}
	printThread(t)
	if t.Unread && t.Clone == feedback.Clone(".") {
		fmt.Printf("If it is not solved: `repokit feedback reply %d \"...\"`\n", t.ID)
		_, err = feedback.Add(feedback.Entry{Seen: t.ID})
	}
	return err
}

func printThread(t *feedback.Thread) {
	head := fmt.Sprintf("%d  %s  %s  %s", t.ID, t.When, t.Repo, strings.TrimSpace(t.About()+" "+t.Version))
	if t.Closed != "" {
		head += "  done " + t.Closed
	}
	fmt.Printf("%s\n   %s\n", head, strings.ReplaceAll(t.Text, "\n", "\n   "))
	if t.Blocked != "" {
		fmt.Printf("   it had just stopped this:\n     %s\n", strings.ReplaceAll(t.Blocked, "\n", "\n     "))
	}
	for _, a := range t.Answers {
		fmt.Printf("   > %s  %s: %s\n", a.When, a.Repo, strings.ReplaceAll(a.Text, "\n", "\n     "))
	}
}
