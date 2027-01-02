package hooks

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"time"
)

// visibility is "public" or "private", and "" when neither the CI nor gh says it.
func (h Hook) visibility() string {
	var event struct {
		Repository struct{ Private *bool }
	}
	if b, err := os.ReadFile(os.Getenv("GITHUB_EVENT_PATH")); err == nil && json.Unmarshal(b, &event) == nil && event.Repository.Private != nil {
		return map[bool]string{true: "private", false: "public"}[*event.Repository.Private]
	}
	ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	cmd := exec.CommandContext(ctx, "gh", "repo", "view", "--json", "visibility", "--jq", ".visibility")
	cmd.Dir, cmd.WaitDelay = h.Root, time.Second
	out, err := cmd.Output()
	switch said := strings.TrimSpace(string(out)); {
	case err != nil || said == "":
		return ""
	case said == "PUBLIC":
		return "public"
	}
	return "private" // also INTERNAL, which only the company sees
}
