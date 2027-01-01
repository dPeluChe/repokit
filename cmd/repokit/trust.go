package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/hooks"
)

func trust(root string) error {
	cfg, err := load(root)
	if err != nil {
		return err
	}
	fmt.Println("The hooks can now run these commands in this clone:")
	showCommands(cfg, "  ")
	return hooks.Trust(root, cfg)
}

func showCommands(cfg *config.Config, indent string) {
	for _, c := range cfg.Checks {
		fmt.Printf("%s%s: %s\n", indent, plainly(c.Name), strings.ReplaceAll(plainly(strings.TrimRight(c.Cmd, "\n")), "\n", "\n"+indent+"    "))
	}
}

// plainly quotes a text that could hide part of itself on a terminal: a person approves what they read.
func plainly(s string) string {
	for _, r := range s {
		if r != '\n' && r != '\t' && !strconv.IsPrint(r) {
			return strconv.Quote(s)
		}
	}
	return s
}

// trustRepos shows every command that waits under a folder. The code of the second call is of exactly what the first
// one printed: a pull in between changes it, and nothing is approved.
func trustRepos(dir, code string) error {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	type one struct {
		root string
		cfg  *config.Config
	}
	var all []one
	ids := ""
	roots := gitx.Below(dir, 3)
	for _, root := range roots {
		if gitx.MainClone(root) != root {
			continue // a worktree shares the approvals of its clone, and its branch is in the list of the clone
		}
		pending, bad, err := hooks.PendingOf(root, version)
		if err != nil {
			return fmt.Errorf("%s: %w", root, err)
		}
		if len(pending)+len(bad) > 0 {
			fmt.Println("\n" + root)
		}
		for _, p := range pending {
			fmt.Println("  " + strings.Join(p.Branches, ", "))
			showCommands(p.Cfg, "    ")
			ids += root + " " + p.ID + "\n"
			all = append(all, one{root, p.Cfg})
		}
		if len(bad) > 0 {
			fmt.Printf("  note  %s does not load in: %s\n", config.File, strings.Join(bad, ", "))
		}
	}
	if len(all) == 0 {
		if code != "" {
			return errors.New("nothing waits for an approval in " + dir)
		}
		fmt.Printf("ok    no command waits for an approval in the %d repos of %s\n", len(roots), dir)
		return nil
	}
	now := fmt.Sprintf("%x", sha256.Sum256([]byte(ids)))[:8]
	if code == "" {
		fmt.Printf("\nNothing is approved yet. A person reads the commands above, and approves all of them with:\n  repokit trust --repos %s --approve %s\nFor only one repo: `repokit trust` inside it, in the branch that has them\n", gitx.Quote(dir), now)
		return nil
	}
	if code != now {
		return fmt.Errorf("these are not the commands of %s, so nothing was approved. Read them again: their code is %s", plainly(code), now)
	}
	for _, o := range all {
		if err := hooks.Trust(o.root, o.cfg); err != nil {
			return fmt.Errorf("%s: %w", o.root, err)
		}
	}
	fmt.Printf("\nApproved: the hooks can now run these commands, %d sets\n", len(all))
	return nil
}
