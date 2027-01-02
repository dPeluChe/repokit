package detect

import (
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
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

func TestMakefile(t *testing.T) {
	const ios = "XB := xcodebuild -scheme App \\\n  -quiet\nBUILD ?= $(XB)\n.PHONY: build\nbuild: generate ## the app\n\t$(BUILD) build\ngenerate:\n\txcodegen\nlint: ## strict\n\txcrun swift-format lint\nl10n: ; python3 x.py\ntest: test-app\ntest-app: generate\n\t$(call FREE) $(XB) test\n"
	for name, c := range map[string]struct {
		files map[string]string
		want  string
	}{
		"an app of Xcode":                     {map[string]string{"Makefile": ios}, "lint: make lint l10n: make l10n test: make test* build: make build*"},
		"it fills what the language does not": {map[string]string{"Makefile": ios, "Package.swift": ""}, "typecheck: swift build* test: swift test* lint: make lint l10n: make l10n"},
		"the language first":                  {map[string]string{"Makefile": "lint:\n\tx\nbuild:\n\tx\n", "go.mod": ""}, "lint: go vet ./... test: go test ./..."},
		"no lint, and a project in a folder":  {map[string]string{"Makefile": "test:\n\tdocker compose -f x.yml build\n", "web/package.json": `{"scripts": {"lint": "x"}}`}, "lint-web: cd web && npm run lint"},
		"a root that calls its folders, or not": {map[string]string{"Makefile": "lint:\n\tshellcheck scripts/*.sh\ntest:\n\tfor d in web api; do (cd $$d && $(MAKE) test) || exit 1; done\n", "web/package.json": `{"scripts": {"lint": "x", "test": "y"}}`, "api/go.mod": ""},
			"lint: make lint lint-api: cd api && go vet ./... test-api: cd api && go test ./... lint-web: cd web && npm run lint test-web: cd web && npm run test"},
		"an app of Xcode with a package": {map[string]string{"Makefile": ios, "Packages/Core/Package.swift": ""},
			"lint: make lint l10n: make l10n test: make test* build: make build* typecheck-Packages-Core: cd Packages/Core && swift build* test-Packages-Core: cd Packages/Core && swift test*"},
		"scripts, and a lint that does nothing": {map[string]string{"Makefile": "lint:\n\ttrue\ntest:\n\t./t.sh\n", "run.sh": "x\n"}, "lint: git ls-files -z '*.sh' | xargs -0 shellcheck test: make test"},
		"scripts, and their own shellcheck":     {map[string]string{"Makefile": "lint:\n\tshellcheck -x -S error scripts/*.sh\n", "scripts/x.sh": "x\n"}, "lint: make lint"},
		"scripts, and another lint":             {map[string]string{"Makefile": "lint:\n\tnpx markdownlint .\n", "scripts/x.sh": "x\n"}, "lint: git ls-files -z '*.sh' | xargs -0 shellcheck lint-make: make lint"},
		"a root with work of its own, and a folder": {map[string]string{"Makefile": "lint:\n\tpython scripts/check.py\n\tcd web && npm run lint\ntest:\n\tmkdir -p out\n\tcd web && npm test\n\tnpm --prefix web test\n", "web/package.json": `{"scripts": {"lint": "x"}}`},
			"lint: make lint lint-web: cd web && npm run lint"},
		"a linter for the folders and something else": {map[string]string{"Makefile": "lint:\n\tswift-format lint App Packages/Core\n", "Packages/Core/Package.swift": ""},
			"lint: make lint typecheck-Packages-Core: cd Packages/Core && swift build* test-Packages-Core: cd Packages/Core && swift test*"},
		"no lint, and nothing else":            {map[string]string{"Makefile": "test:\n\tdocker compose -f x.yml build\n"}, "test: make test*"},
		"a variable and a pattern are no rule": {map[string]string{"Makefile": "lint := x\ntest ::= y\n%.o: %.c\n\tcc\n"}, ""},
	} {
		root := t.TempDir()
		for _, f := range slices.Sorted(maps.Keys(c.files)) {
			if err := errors.Join(os.MkdirAll(filepath.Dir(filepath.Join(root, f)), 0o700), os.WriteFile(filepath.Join(root, f), []byte(c.files[f]), 0o600)); err != nil {
				t.Fatal(err)
			}
		}
		for _, args := range [][]string{{"init", "-q"}, {"add", "."}} {
			if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
				t.Fatal(string(out))
			}
		}
		var got []string
		checks, _ := Checks(root)
		for _, k := range checks {
			if Heavy(root, k.Cmd) {
				k.Cmd += "*"
			}
			got = append(got, k.Name+": "+k.Cmd)
		}
		if s := strings.Join(got, " "); s != c.want {
			t.Errorf("%s: %q, want %q", name, s, c.want)
		}
	}
}

func TestHeavy(t *testing.T) {
	root := t.TempDir()
	if err := errors.Join(os.MkdirAll(filepath.Join(root, "my app"), 0o700), os.Symlink(".", filepath.Join(root, "again")),
		os.WriteFile(filepath.Join(root, "my app", "Makefile"), []byte("typecheck:\n\txcodebuild build\n"), 0o600),
		os.WriteFile(filepath.Join(root, "build.mk"), []byte("build:\n\txcodebuild build\n"), 0o600)); err != nil {
		t.Fatal(err)
	}
	copies := func(s string) string { return strings.Repeat("npm run "+s+"; ", 400) + "true" }
	for f, text := range map[string]string{
		"package.json": `{"scripts": {"build": "npm run native && vite build", "native": "cd native && cargo build --release", "lint": "eslint .", "loop": "npm run loop", "a": "` + copies("b") + `", "b": "` + copies("c") + `", "c": "` + copies("lint") + `"}}`,
		"Makefile":     "app:\n\t@./gradlew assemble\nturn:\n\trepokit turn -- xcodebuild build\nself: self\n\tmake self\nsays:\n\t# cargo test --release, too slow\n\t@echo xcodebuild finished\nlink:\n\t$(MAKE) -C again link\nmore:\n\tscripts/more.sh && ${BIN} --all\nBIN = docker compose -f x.yml up --build\n",
	} {
		if err := os.WriteFile(filepath.Join(root, f), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	app := "'" + filepath.Join(root, "my app") + "'"
	for cmd, want := range map[string]bool{
		"npm run build": true, "make app": true, "make": true, "make -j4 V=1 app": true, "cd native && make -C .. app": true, "cargo +nightly test": true,
		"docker buildx build .": true, "docker build -t x .": true, "scripts/throttle.sh xcodebuild": true,
		"cd 'my app' && make typecheck": true, "(cd 'my app' && make typecheck)": true, "make more": true, "bash -lc 'make app'": true, "docker compose -p x build web": true,
		"make -f build.mk build": true, "make --file=build.mk": true, "make -sfbuild.mk build": true, "make -j 4": true, "make --directory 'my app' typecheck": true,
		"bash -l -c 'make app'": true, "bash --login -c 'make app'": true, "bash -o pipefail -c 'make app'": true, "bash -euo pipefail -c 'make app'": true,
		"bash -c -l 'make app'": true, "bash +e -O extglob --rcfile x -c -- 'make app'": true, "bash -c 'echo x' 'make app'": false, "bash -o pipefail 'make app'": false,
		"make -C " + app + " typecheck": true, "make --directory=" + app + " typecheck": true, "make -C /none -f " + root + "/build.mk build": true,
		"npm --prefix " + root + " run native": true, "make -f /dev/stdin build": false,
		"cd native && npm --prefix=.. run native": true, "cd native && npm run -s native --prefix ..": true, "npm run lint -- --prefix native": false, "npm -s run native": true,
		"pnpm -r native": false, "yarn native -C x": true,
		"x=$(cd 'my app' && echo x); make typecheck": false, "x=$(cd 'my app' && make typecheck)": true, "(cd 'my app'; make typecheck)": true,
		"cd 'my app' | cat; make typecheck": false, "cd 'my app' & make typecheck": false, "make -f none.mk app": false,
		"make says": false, "grep xcodebuild build.log": false, "docker compose up build": false, "npm test # cargo build": false, "make link": false, "npm run a": false,
		"(cd 'my app'); make typecheck": false, "xcodebuild -version": false, "repokit turn -- make app": false, "command -v xcodebuild": false,
		"cargo clippy --all-targets": false, "npm run lint": false, "npm run loop": false, "make self": false, "make turn": false, "make nothing": false,
		"cargo fmt --check": false, "docker compose up -d": false, "swift-format lint": false, "go test ./...": false, "cat docs/xcodebuild.md": false,
	} {
		if Heavy(root, cmd) != want {
			t.Errorf("%q: %v", cmd, !want)
		}
	}
}

// npm takes its flags from anywhere before a `--`; the others give the script what comes after its name.
func TestScriptOfAnotherFolder(t *testing.T) {
	root := t.TempDir()
	for f, text := range map[string]string{
		"package.json":        `{"workspaces": ["web"], "scripts": {"build": "echo root", "app": "xcodebuild build", "test": "xcodebuild test", "deploy": "xcodebuild archive"}}`,
		"web/package.json":    `{"name": "web", "scripts": {"build": "xcodebuild build", "app": "echo web"}}`,
		"api/package.json":    `{"scripts": {"install": "xcodebuild build", "ci": "echo ci", "rebuild": "echo r"}}`,
		"pnpm-workspace.yaml": "packages:\n  - web\n",
	} {
		if err := errors.Join(os.MkdirAll(filepath.Dir(filepath.Join(root, f)), 0o700), os.WriteFile(filepath.Join(root, f), []byte(text), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	for cmd, want := range map[string]bool{
		"npm run build -w web": true, "npm run build --workspace web": true, "npm run build --workspace=web": true, "npm -w web run build": true,
		"npm run build -C web": true, "npm run build --prefix web": true, "npm run build -- --prefix web": false, "npm run app -w web": false,
		"npm run app -w @x/web": false, "npm run app -w web -w api": false, "npm run app --workspaces": false, "npm run app -- -w web": true,
		"yarn run build --prefix web": false, "yarn run app --prefix web": true, "yarn --cwd web build": true, "yarn app --cwd web": true,
		"pnpm -C web build": true, "pnpm run app -C web": true, "pnpm --filter web app": false, "pnpm app --filter web": true,
		"bun --cwd=web run build": true, "bun run --cwd web build": true, "bun run app --cwd web": true, "bun run --filter web app": false,
		"pnpm -w app": true, "cd web && pnpm --workspace-root app": true, "cd web && pnpm -w run build": false, "pnpm -C web -w app": true, "cd / && pnpm -w app": false,
		"bun test": false, "bun run test": true, "bun app": true, "cd web && bun build": false, "cd web && bun run build": true,
		"npm app": false, "npm test": true, "pnpm test": true, "pnpm deploy": false, "pnpm run deploy": true, "yarn deploy": true,
	} {
		if Heavy(root, cmd) != want {
			t.Errorf("%q: %v", cmd, !want)
		}
	}
	for cmd, want := range map[string]bool{
		"npm ci": true, "npm i": true, "npm clean-install --no-audit": true, "npm cit": true, "npm t": false, "npm run ci": false, "npm run rebuild": false,
		"bun ci": true, "bun i": true, "bun run ci": false, "bun rebuild": false, "pnpm i": true, "pnpm rebuild": true, "pnpm ci": false, "pnpm run rebuild": false,
		"yarn": true, "yarn --frozen-lockfile": true, "yarn install": true, "yarn ci": false, "yarn rebuild": false,
	} {
		if Heavy(root, "cd api && "+cmd) != want {
			t.Errorf("api %q: %v", cmd, !want)
		}
	}
	for cmd, want := range map[string]bool{
		"pnpm install -C api": true, "pnpm i --dir api": true, "pnpm add --dir=api x": true, "bun install --cwd api": true, "bun --cwd api rm x": true, "yarn install --cwd api": true,
		"pnpm run install -C api": false, "bun run install --cwd api": false,
	} {
		if Heavy(root, cmd) != want {
			t.Errorf("root %q: %v", cmd, !want)
		}
	}
	for cmd, want := range map[string]bool{
		"npm run build -w web": true, "npm run build --prefix web": true, "yarn build --cwd web": false, "yarn --cwd web build": true, "npm --prefix web ci": true, "npm run build": false,
		"cd web && pnpm app": true, "cd web && pnpm -w app": false, "cd web && npm --prefix .. test": false,
	} {
		if delegates(root, cmd, []string{"web"}) != want {
			t.Errorf("delegates %q: %v", cmd, !want)
		}
	}
}

func TestReaches(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "Makefile"), []byte("says:\n\techo web looks fine\nall:\n\tfor d in web api; do (cd $$d && x); done\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for cmd, want := range map[string]bool{
		"make all": true, "cd web && x": true, "npm --prefix web test": true, "x ./web/a": true, "make lint-web": true,
		"make says": false, "x webpack": false, "cd api && x": false,
	} {
		if Reaches(root, cmd, "web") != want {
			t.Errorf("%q: %v", cmd, !want)
		}
	}
}
