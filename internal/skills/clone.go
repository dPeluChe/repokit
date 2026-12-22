package skills

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dPeluChe/repokit/internal/gitx"
)

// Clone is a repo that some agent folder links to.
type Clone struct {
	Root, Name string
	Skills     []Skill
}

func (c *Clone) add(s Skill) { c.Skills = append(c.Skills, s) }

func (c *Clone) has(real string) bool {
	return slices.ContainsFunc(c.Skills, func(s Skill) bool { return s.Real == real })
}

// home is the folder of the clone that holds its skills.
func (c *Clone) home() string { return filepath.Dir(c.Skills[0].Real) }

// All are the skills the clone has, linked or not. A repo that is one skill has only that one.
func (c *Clone) All() (all []Skill) {
	if c.Skills[0].Real == c.Root {
		return c.Skills
	}
	found, _ := filepath.Glob(filepath.Join(c.home(), "*", "SKILL.md"))
	for _, f := range found {
		dir := filepath.Dir(f)
		all = append(all, Skill{Name: filepath.Base(dir), Path: dir, Real: dir})
	}
	return all
}

var ownerRepo = regexp.MustCompile(`([\w.-]+/[\w.-]+?)(\.git)?/?$`)

func remoteName(root string) string {
	url, _ := gitx.Run(root, "remote", "get-url", "origin")
	if m := ownerRepo.FindStringSubmatch(url); m != nil && !filepath.IsAbs(url) {
		return m[1]
	}
	return filepath.Base(root)
}

// State is how a clone is against its remote. Every agent loads the files that are checked
// out, so another branch, or old commits, is what they all get.
type State struct {
	Branch, Main string
	Changed      int // files with changes nobody committed
	Behind       int
	Unknown      string // why the remote could not be read
}

const fetchTime = 20 * time.Second

func (c *Clone) State() (s State, err error) {
	s.Branch, _ = gitx.Run(c.Root, "symbolic-ref", "--quiet", "--short", "HEAD")
	changed, err := gitx.Files(c.Root, "status", "--porcelain", "-z", "--", ".")
	if err != nil {
		return s, err
	}
	s.Changed = len(changed)
	remote := gitx.DefaultBranch(c.Root)
	main, published := strings.CutPrefix(remote, "origin/")
	if !published {
		s.Unknown = "it has no `origin` to compare with"
		return s, nil
	}
	s.Main = main
	ctx, cancel := context.WithTimeout(context.Background(), fetchTime)
	defer cancel()
	fetch := exec.CommandContext(ctx, "git", "fetch", "--quiet", "origin")
	fetch.Dir, fetch.Env = c.Root, append(gitx.CleanEnv(c.Root), "GIT_TERMINAL_PROMPT=0")
	if out, err := fetch.CombinedOutput(); err != nil {
		s.Unknown = "could not reach the remote: " + firstLine(string(out), err)
	}
	n, err := gitx.Run(c.Root, "rev-list", "--count", "HEAD.."+remote)
	if err != nil {
		return s, err
	}
	s.Behind, err = strconv.Atoi(n)
	return s, err
}

func firstLine(out string, err error) string {
	if l, _, _ := strings.Cut(strings.TrimSpace(out), "\n"); l != "" {
		return l
	}
	return err.Error()
}

// Update brings the clone to its remote and links the skills that came with it in the folders
// that already had one of its skills. It never touches a branch or a change of somebody.
func (c *Clone) Update(folders []Folder, s State) (linked []string, err error) {
	if s.Branch != s.Main {
		return nil, fmt.Errorf("it is on %s, not on %s: finish that work first", branchName(s.Branch), s.Main)
	}
	before := c.All()
	if _, err := gitx.Run(c.Root, "merge", "--ff-only", "--quiet", "origin/"+s.Main); err != nil {
		return nil, err
	}
	for _, n := range c.All() {
		if slices.ContainsFunc(before, func(b Skill) bool { return b.Name == n.Name }) {
			continue
		}
		for _, f := range folders {
			if !slices.ContainsFunc(f.Skills, func(s Skill) bool { return c.has(s.Real) }) {
				continue
			}
			to := filepath.Join(f.Dir, n.Name)
			if err := os.Symlink(n.Real, to); errors.Is(err, os.ErrExist) {
				continue // the folder of this agent is a link to one already done
			} else if err != nil {
				return linked, err
			}
			linked = append(linked, to)
		}
	}
	return linked, nil
}

func branchName(b string) string {
	if b == "" {
		return "a commit without a branch"
	}
	return b
}
