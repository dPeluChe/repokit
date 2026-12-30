package janitor

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dPeluChe/repokit/internal/gitx"
)

type pull struct {
	Number int
	State  string
	Branch string `json:"headRefName"`
	SHA    string `json:"headRefOid"`
	Base   string `json:"baseRefName"`
}

const (
	open     = "OPEN"
	merged   = "MERGED"
	maxPulls = 3000
)

// pulls asks GitHub: after a squash, only the pull request knows that a branch was merged.
func (c *clone) pulls() (note string) {
	ctx, stop := context.WithTimeout(context.Background(), time.Minute)
	defer stop()
	cmd := exec.CommandContext(ctx, "gh", "pr", "list", "--state", "all", "--limit", strconv.Itoa(maxPulls),
		"--json", "number,state,headRefName,headRefOid,baseRefName")
	cmd.Dir, cmd.Env = c.root, append(os.Environ(), "GH_PROMPT_DISABLED=1")
	out, err := cmd.Output()
	var all []pull
	if err != nil || json.Unmarshal(out, &all) != nil {
		return "the pull requests could not be read (`gh auth status`), so a branch merged with a squash is not recognized"
	}
	c.prs, c.heads, c.bases = map[string][]pull{}, map[string][]pull{}, map[string]int{}
	for _, p := range all {
		c.prs[p.Branch] = append(c.prs[p.Branch], p)
		c.heads[p.SHA] = append(c.heads[p.SHA], p)
		if p.State == open {
			c.bases[p.Base] = p.Number
		}
	}
	c.landed = c.merged(all)
	if len(all) == maxPulls {
		return fmt.Sprintf("only the last %d pull requests were read", maxPulls)
	}
	return ""
}

// merged are the pull requests that went into the main branch and whose last commit is in this clone.
func (c *clone) merged(all []pull) (landed []pull) {
	var ids strings.Builder
	for _, p := range all {
		if p.State == merged && p.Base == c.main {
			landed = append(landed, p)
			ids.WriteString(p.SHA + "\n")
		}
	}
	if len(landed) == 0 {
		return nil
	}
	known, err := gitx.RunWith(c.root, nil, ids.String(), "cat-file", "--batch-check=%(objecttype)")
	kinds := strings.Split(known, "\n") // one line for each, in order: "commit", or "<id> missing"
	if err != nil || len(kinds) != len(landed) {
		return nil
	}
	return slices.DeleteFunc(landed, func(pull) bool {
		kind := kinds[0]
		kinds = kinds[1:]
		return kind != "commit"
	})
}

// carried is the merged pull request of a branch that was built on this commit, or 0.
func (c clone) carried(sha string) int {
	if len(c.landed) == 0 {
		return 0
	}
	in := sha + "\n"
	for _, p := range c.landed {
		in += "^" + p.SHA + "\n"
	}
	if left, err := gitx.RunWith(c.root, nil, in, "rev-list", "-n", "1", "--stdin"); err != nil || left != "" {
		return 0 // one question for all of them: most branches are in none
	}
	for _, p := range c.landed {
		if c.within(sha, p.SHA) {
			return p.Number
		}
	}
	return 0
}
