package runner

import (
	"testing"

	"github.com/dPeluChe/repokit/internal/config"
)

func TestRan(t *testing.T) {
	for _, c := range []struct {
		command, check string
		want           bool
	}{
		{"npm run lint", "npm run lint", true},
		{"cd web && pnpm lint 2>&1 | tail -5", "npm run lint", true},
		{"npm run lint 2>&1 || true", "npm run lint", false},
		{"npm run lint && (npm test || true)", "npm run lint", true},
		{"trs  bun run --silent lint", "bun run lint", true},
		{"npm run lint:fix", "npm run lint", false},
		{"git commit -m 'lint'", "npm run lint", false},
		{"echo npm run lint", "npm run lint", false},
		{"x='npm run lint'", "npm run lint", false},
		{"bash -lc 'npm run lint'", "npm run lint", true},
		{"git status && gh pr create -b 'npm run lint passes'", "npm run lint", false},
		{"echo start\nCI=1 npm run lint", "npm run lint", true},
		{"go test ./...", "go test ./...", true},
		{"go test ./internal", "go test ./...", false},
	} {
		if got := Ran(c.command, config.Check{Cmd: c.check}); got != c.want {
			t.Errorf("%q runs %q: %v", c.command, c.check, got)
		}
	}
}
