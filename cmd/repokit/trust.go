package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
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
	hooks.Show(os.Stdout, cfg.Checks, "  ")
	return hooks.Trust(root, cfg)
}

// trustRepos shows every command that waits under a folder. The code of the second call is of exactly what the first
// one printed: a pull in between changes it, and nothing is approved.
func trustRepos(dir, code string) error {
	dir, roots, err := clonesIn(dir)
	if err != nil {
		return err
	}
	type one struct {
		root string
		cfg  *config.Config
	}
	var all []one
	ids := ""
	for _, root := range roots { // with its worktrees: they share its approvals
		pending, bad, err := hooks.PendingOf(root, version)
		if err != nil {
			return fmt.Errorf("%s: %w", root, err)
		}
		if len(pending)+len(bad) > 0 {
			fmt.Println("\n" + root)
		}
		for _, p := range pending {
			fmt.Println("  " + strings.Join(p.Where, ", "))
			hooks.Show(os.Stdout, p.Cfg.Checks, "    ")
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
		fmt.Printf("ok    no command waits for an approval in the %d repos of %s, %s\n", len(roots), dir, reach)
		return nil
	}
	now := fmt.Sprintf("%x", sha256.Sum256([]byte(ids)))[:8]
	if code == "" {
		fmt.Printf("\nNothing is approved yet. A person reads the commands above, and approves all of them with:\n  repokit trust --repos %s --approve %s\nFor only one repo: `repokit trust` inside it, in the branch that has them\n", gitx.Quote(dir), now)
		return nil
	}
	if code != now {
		return fmt.Errorf("these are not the commands of %s, so nothing was approved. Read them again: their code is %s", hooks.Plainly(code), now)
	}
	for _, o := range all {
		if err := hooks.Trust(o.root, o.cfg); err != nil {
			return fmt.Errorf("%s: %w", o.root, err)
		}
	}
	fmt.Printf("\nApproved: the hooks can now run these commands, %d sets\n", len(all))
	return nil
}
