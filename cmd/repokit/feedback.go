package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/dPeluChe/repokit/internal/feedback"
	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/secrets"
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
		all := slices.Contains(rest, "--all")
		rest = slices.DeleteFunc(slices.Clone(rest), func(a string) bool { return a == "--all" })
		if len(rest) > 1 {
			return errors.New("list takes one name: `repokit feedback list [skill] [--all]`")
		}
		return listFeedback(strings.Join(rest, ""), all)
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
	e := feedback.Entry{Version: version, Keeper: feedback.Repokit}
	if cmd == "--skill" {
		if len(rest) != 2 {
			return errors.New("name the skill and put the text in quotes: `repokit feedback --skill <name> \"...\"`")
		}
		if err := aboutSkill(&e, rest[0]); err != nil {
			return err
		}
		args = rest[1:]
	}
	if len(args) > 1 {
		return errors.New("put the text in quotes: " + howFeedback)
	}
	if err := sign(&e, args[0]); err != nil {
		return err
	}
	if root, err := gitx.Root("."); err == nil && e.Skill == "" {
		e.Blocked = feedback.LastBlock(root)
	}
	if rule, err := secrets.Text("feedback.txt", e.Blocked); err != nil || rule != "" {
		e.Blocked = ""
	}
	id, err := feedback.Add(e)
	if err != nil {
		return err
	}
	fmt.Printf("Saved as number %d on this machine; it is not sent anywhere. A session in this repo will say when there is an answer\n", id)
	return nil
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
	s, clone := r.Find(name)
	if s == nil {
		return fmt.Errorf("no agent of this machine has a skill named %q; `repokit skills` checks them", name)
	}
	e.Skill, e.Version, e.Keeper = s.Name, "", ""
	if clone != nil {
		e.Keeper = clone.Name
		e.Version, _ = gitx.Run(clone.Root, "rev-parse", "--short", "HEAD")
	}
	return nil
}

// sign checks the text and says where it comes from.
func sign(e *feedback.Entry, text string) error {
	e.Text = strings.TrimSpace(text)
	if e.Text == "" || strings.HasPrefix(e.Text, "-") || !strings.Contains(e.Text, " ") {
		return fmt.Errorf("%q does not say much: write what happened and what you expected", text)
	}
	if rule, err := secrets.Text("feedback.txt", e.Text); err != nil {
		return err
	} else if rule != "" {
		return fmt.Errorf("the text has a possible secret (%s): take it out and try again", rule)
	}
	if root, err := gitx.Root("."); err == nil {
		e.Repo, e.Clone = filepath.Base(root), feedback.Clone(root)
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
	e := feedback.Entry{Version: version}
	if err := sign(&e, text); err != nil {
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
	if t.Clone == "" || t.Clone == e.Clone {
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
		if about != "" && t.About() != about || t.Closed != "" && !all {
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
	if root, err := gitx.Root("."); err == nil && t.Unread && t.Clone != "" && feedback.Clone(root) == t.Clone {
		_, err := feedback.Add(feedback.Entry{Seen: t.ID, Clone: t.Clone})
		fmt.Printf("If it is not solved: `repokit feedback reply %d \"...\"`\n", t.ID)
		return err
	}
	return nil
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
