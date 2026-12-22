package skills

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/dPeluChe/repokit/internal/gitx"
)

// Clone is a repo that some agent folder links to.
type Clone struct {
	Root, Name string
	Skills     []Skill
}

// in is true when the folder links to one of its skills.
func (c *Clone) in(f Folder) bool {
	return slices.ContainsFunc(f.Skills, func(s Skill) bool {
		return slices.ContainsFunc(c.Skills, func(o Skill) bool { return o.Real == s.Real })
	})
}

// home is the folder of the clone that holds its skills.
func (c *Clone) home() string { return filepath.Dir(c.Skills[0].Real) }

// names are the skills the clone has, linked or not. A repo that is one skill has no others.
func (c *Clone) names() (all []string) {
	if c.Skills[0].Real == c.Root {
		return nil
	}
	found, _ := filepath.Glob(filepath.Join(c.home(), "*", "SKILL.md"))
	for _, f := range found {
		all = append(all, filepath.Base(filepath.Dir(f)))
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

// On is the branch in words.
func (s State) On() string {
	if s.Branch == "" {
		return "a commit without a branch"
	}
	return s.Branch
}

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
	if _, err := gitx.Remote(c.Root, gitx.CleanEnv(c.Root), "fetch", "--quiet", "origin"); err != nil {
		s.Unknown = "could not reach the remote: " + err.Error()
	}
	n, err := gitx.Run(c.Root, "rev-list", "--count", "HEAD.."+remote)
	if err != nil {
		return s, err
	}
	s.Behind, err = strconv.Atoi(n)
	return s, err
}

// Update brings the clone to its remote and links the skills that came with it in the folders
// that already had one of its skills. failed are the links it could not make. It never touches
// a branch or a change of somebody.
func (c *Clone) Update(folders []Folder, s State) (linked, failed []string, err error) {
	if s.Branch != s.Main {
		return nil, nil, fmt.Errorf("it is on %s, not on %s: finish that work first", s.On(), s.Main)
	}
	before := c.names()
	if _, err := gitx.Run(c.Root, "merge", "--ff-only", "--quiet", "origin/"+s.Main); err != nil {
		return nil, nil, err
	}
	for _, n := range c.names() {
		if slices.Contains(before, n) {
			continue
		}
		for _, f := range folders {
			if !c.in(f) {
				continue
			}
			from, to := filepath.Join(c.home(), n), filepath.Join(f.Dir, n)
			if err := os.Symlink(from, to); errors.Is(err, os.ErrExist) {
				continue // the folder of this agent is a link to one already done
			} else if err != nil {
				failed = append(failed, fmt.Sprintf("%v: `ln -s %s %s`", err, from, to))
				continue
			}
			linked = append(linked, to)
		}
	}
	return linked, failed, nil
}
