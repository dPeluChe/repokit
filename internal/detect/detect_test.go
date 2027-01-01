package detect

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNode(t *testing.T) {
	for name, c := range map[string]struct {
		files map[string]string
		want  string
	}{
		"a tsconfig that only points to others": {map[string]string{"package.json": "{}",
			"tsconfig.json": `{"files": [], "references": [{"path": "./tsconfig.app.json"}]}`}, "typecheck: npx --no-install tsc -b --noEmit"},
		"one with code of its own": {map[string]string{"package.json": "{}",
			"tsconfig.json": `{"include": ["src"], "references": [{"path": "./tsconfig.node.json"}]}`}, "typecheck: npx --no-install tsc --noEmit"},
		"only a build":                      {map[string]string{"package.json": `{"scripts": {"dev": "vite", "build": "vite build"}}`, "yarn.lock": ""}, "build: yarn run build"},
		"a build beside other checks":       {map[string]string{"package.json": `{"scripts": {"build": "x", "lint": "y"}}`}, "lint: npm run lint"},
		"nothing to run":                    {map[string]string{"package.json": `{"scripts": {"dev": "vite"}}`}, ""},
		"a build of Go is not the last one": {map[string]string{"package.json": `{"scripts": {"build": "x"}}`, "go.mod": "module x"}, "lint: go vet ./... test: go test ./..."},
	} {
		root := t.TempDir()
		for f, text := range c.files {
			if err := os.WriteFile(filepath.Join(root, f), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		got := ""
		checks, _ := Checks(root)
		for _, k := range checks {
			if got != "" {
				got += " "
			}
			got += k.Name + ": " + k.Cmd
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
