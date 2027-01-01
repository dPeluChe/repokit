package runner

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNotInstalled(t *testing.T) {
	const deps = `{"devDependencies": {"typescript": "^5"}}`
	for _, c := range []struct {
		name, command, want string
		files               map[string]string
	}{
		{"root", "npx tsc", "npm install", map[string]string{"package.json": deps}},
		{"installed", "npx tsc", "", map[string]string{"package.json": deps, "node_modules/a": ""}},
		{"no dependencies", "npx tool", "", map[string]string{"package.json": "{}"}},
		{"folder", "cd api && npx tsc", "cd api && npm install", map[string]string{"api/package.json": deps}},
		{"its own lockfile, under an installed root", "cd web && npx tsc", "cd web && npm ci", map[string]string{"package.json": deps, "package-lock.json": "{}", "node_modules/a": "", "web/package.json": deps, "web/package-lock.json": "{}"}},
		{"workspace installed in the root", "cd apps/web && npx tsc", "", map[string]string{"package-lock.json": "{}", "node_modules/a": "", "apps/web/package.json": deps}},
		{"pnpm workspace", "cd apps/web && npx tsc", "pnpm install --frozen-lockfile", map[string]string{"package.json": "{}", "pnpm-lock.yaml": "", "pnpm-workspace.yaml": "", "apps/web/package.json": deps}},
		{"pnpm workspace, from the root", "eslint .", "pnpm install --frozen-lockfile", map[string]string{"package.json": "{}", "pnpm-lock.yaml": "", "pnpm-workspace.yaml": ""}},
		{"its own line", "set -e\ncd api\nnpx tsc\n", "cd api && npm install", map[string]string{"api/package.json": deps}},
		{"from the one before", "cd srv && ls && cd ../api && npx tsc", "cd api && npm install", map[string]string{"api/package.json": deps}},
		{"one inside another", "cd apps && cd web && npx tsc", "cd apps/web && npm install", map[string]string{"apps/web/package.json": deps}},
		{"subshells", "(cd a && go vet ./...) && (cd b && npx tsc)", "cd b && npm install", map[string]string{"b/package.json": deps}},
		{"another subshell", "( cd a && (ls) && npx tsc ); cd b", "cd b && npm install", map[string]string{"b/package.json": deps}},
		{"a space after the parenthesis", "true && ( cd api && npx tsc )", "cd api && npm install", map[string]string{"api/package.json": deps}},
		{"back to the one before", "cd srv && ls && cd - && cd api && npx tsc", "cd api && npm install", map[string]string{"api/package.json": deps}},
		{"from the top", "cd \"$(git rev-parse --show-toplevel)\" && cd api && npx tsc", "cd api && npm install", map[string]string{"api/package.json": deps}},
		{"an old lockfile in an installed workspace", "cd apps/web && npx tsc", "", map[string]string{"package.json": `{"workspaces": ["apps/*"]}`, "package-lock.json": "{}", "node_modules/a": "", "apps/web/package.json": deps, "apps/web/package-lock.json": "{}"}},
		{"out of the repo", "cd .. && npx tsc", "", map[string]string{"a.ts": ""}},
	} {
		root := t.TempDir()
		for name, text := range c.files {
			p := filepath.Join(root, name)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		o := outcome{code: 127}
		o.Cmd = c.command
		if got := install(root, o); got != c.want {
			t.Errorf("%s: %q", c.name, got)
		}
	}
}
