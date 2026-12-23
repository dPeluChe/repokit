package janitor

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"time"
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
	c.prs, c.heads, c.bases = map[string][]pull{}, map[string][]pull{}, map[string]int{}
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
	c.known = true
	for _, p := range all {
		c.prs[p.Branch] = append(c.prs[p.Branch], p)
		c.heads[p.SHA] = append(c.heads[p.SHA], p)
		if p.State == open {
			c.bases[p.Base] = p.Number
		}
	}
	if len(all) == maxPulls {
		return fmt.Sprintf("only the last %d pull requests were read", maxPulls)
	}
	return ""
}
