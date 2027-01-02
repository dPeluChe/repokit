// Package detect proposes the checks of a repo from the files it already has.
package detect

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/dPeluChe/repokit/internal/config"
	"github.com/dPeluChe/repokit/internal/gitx"
	"github.com/dPeluChe/repokit/internal/tree"
)

func Exists(root, name string) bool {
	_, err := os.Stat(filepath.Join(root, name))
	return err == nil
}

// Read is a file's text, empty when it is not there.
func Read(root, name string) string {
	file := at(root, name)
	if info, err := os.Stat(file); err != nil || !info.Mode().IsRegular() { // `make -f /dev/stdin` would wait for ever
		return ""
	}
	b, _ := os.ReadFile(file)
	return string(b)
}

// Checks proposes commands for the project at the root, or for the ones in its folders when
// the root has none; source says where they came from.
func Checks(root string) (checks []config.Check, source string) {
	if checks, source = stacks(root); len(checks) > 0 {
		return checks, source
	}
	var from []string
	dirs := Projects(root)
	for _, dir := range dirs {
		found, stack := stacks(filepath.Join(root, dir))
		for _, c := range found {
			name := c.Name + "-" + strings.ReplaceAll(dir, "/", "-")
			c.Name = name
			for n := 2; slices.ContainsFunc(checks, func(o config.Check) bool { return o.Name == c.Name }); n++ {
				c.Name = fmt.Sprintf("%s-%d", name, n) // a/b and a-b
			}
			c.Cmd = "cd " + quote(dir) + " && " + c.Cmd
			c.When = globSign.ReplaceAllString(dir, `\$0`) + "/**"
			checks = append(checks, c)
		}
		if len(found) > 0 {
			from = append(from, dir+" ("+stack+")")
		}
	}
	if len(checks) > 0 {
		// the root can be an app that only its Makefile knows, or a Makefile that calls the folders again
		own := slices.DeleteFunc(makeTargets(root, false), func(c config.Check) bool {
			return delegates(root, c.Cmd, dirs)
		})
		if len(own) > 0 {
			from = append(from, "make")
		}
		return append(own, checks...), strings.Join(from, ", ")
	}
	if checks = makeTargets(root, true); len(checks) > 0 {
		return checks, "make"
	}
	return build(root)
}

// build is the only proof a site without lint, types or tests has.
func build(root string) ([]config.Check, string) {
	if pkg := readPackage(root); pkg != nil && pkg.Scripts["build"] != "" {
		run, _ := manager(root)
		return []config.Check{{Name: "build", Cmd: run + " build"}}, "node"
	}
	return nil, ""
}

var (
	manifests = []string{"package.json", "go.mod", "Cargo.toml", "pyproject.toml", "Package.swift"}
	manifest  = regexp.MustCompile(`^(.+)/(` + strings.ReplaceAll(strings.Join(manifests, "|"), ".", `\.`) + `)$`)
)

// Member is true for a folder of the same kind as the root: its commands already cover it.
func Member(root, dir string) bool {
	return slices.ContainsFunc(manifests, func(m string) bool { return Exists(root, m) && Exists(root, dir+"/"+m) })
}

// Projects are the folders that hold a project of their own, outermost first.
func Projects(root string) (dirs []string) {
	files, _ := gitx.AllFiles(root)
	for _, f := range files {
		if m := manifest.FindStringSubmatch(f); m != nil && !tree.Borrowed(f) && !aside.MatchString(f) && !slices.Contains(dirs, m[1]) {
			dirs = append(dirs, m[1])
		}
	}
	slices.SortStableFunc(dirs, func(a, b string) int { return strings.Count(a, "/") - strings.Count(b, "/") })
	var out []string
	for _, d := range dirs {
		if !slices.ContainsFunc(out, func(o string) bool { return strings.HasPrefix(d, o+"/") }) {
			out = append(out, d)
		}
	}
	return out
}

var (
	aside     = regexp.MustCompile(`(^|/)(examples?|\.[^/]+)/`)
	globSign  = regexp.MustCompile(`[\\*?\[\]{}]`)
	plainName = regexp.MustCompile(`^[\w./@-]+$`)
)

// quote leaves plain names alone: the command is read by people.
func quote(s string) string {
	if plainName.MatchString(s) {
		return s
	}
	return gitx.Quote(s)
}

func stacks(root string) (checks []config.Check, source string) {
	var from []string
	taken := map[string]bool{}
	add := func(name string, found []config.Check) {
		if len(found) > 0 {
			from = append(from, name)
		}
		for _, c := range found {
			if taken[c.Name] {
				c.Name += "-" + name
			}
			taken[c.Name] = true
			checks = append(checks, c)
		}
	}
	for _, s := range []struct {
		name string
		find func(string) []config.Check
	}{{"node", node}, {"go", golang}, {"rust", rust}, {"python", python}, {"swift", swift}} {
		add(s.name, s.find(root))
	}
	lint := calls(root, "make lint")
	scripts := len(checks) == 0
	if scripts && !slices.ContainsFunc(lint, func(c call) bool { _, ok := c.after("shellcheck"); return ok }) {
		add("shell", shell(root))
	}
	if len(checks) > 0 { // only what nobody else gave: its build is one of theirs
		add("make", slices.DeleteFunc(makeTargets(root, false), func(c config.Check) bool {
			return c.Name == "build" || taken[c.Name] && (!scripts || !slices.ContainsFunc(lint, call.works))
		}))
	}
	return checks, strings.Join(from, ", ")
}

type manifestNode struct {
	Scripts         map[string]string
	Dependencies    map[string]string
	DevDependencies map[string]string
	Workspaces      json.RawMessage
}

// HasPackages is a project that needs an install before its commands work.
func HasPackages(root string) bool {
	pkg := readPackage(root)
	return pkg != nil && (len(pkg.Dependencies)+len(pkg.DevDependencies) > 0 || Workspace(root))
}

// Workspace is the root of several packages with one install.
func Workspace(root string) bool {
	pkg := readPackage(root)
	return pkg != nil && len(pkg.Workspaces) > 0 || Exists(root, "pnpm-workspace.yaml")
}

func readPackage(root string) *manifestNode {
	var pkg manifestNode
	if json.Unmarshal([]byte(Read(root, "package.json")), &pkg) != nil {
		return nil
	}
	return &pkg
}

// noFiles is a tsconfig that only points to others: plain tsc checks nothing with it. One that also has code
// of its own fails with `-b --noEmit` (TS6310), and there plain tsc does see the code.
var noFiles = regexp.MustCompile(`"(files|include)"\s*:\s*\[\s*\]`)

func node(root string) (cs []config.Check) {
	pkg := readPackage(root)
	if pkg == nil {
		return nil
	}
	run, exec := manager(root)
	if pkg.Scripts["lint"] != "" {
		cs = append(cs, config.Check{Name: "lint", Cmd: run + " lint"})
	}
	typecheck := ""
	for _, s := range []string{"typecheck", "type-check", "check-types", "tsc"} {
		if pkg.Scripts[s] != "" {
			typecheck = run + " " + s
			break
		}
	}
	_, astro := pkg.DevDependencies["@astrojs/check"]
	if _, dep := pkg.Dependencies["@astrojs/check"]; dep {
		astro = true
	}
	tsconfig := Read(root, "tsconfig.json")
	switch {
	case typecheck != "":
	case astro:
		typecheck = exec + " astro check"
	case strings.Contains(tsconfig, `"references"`) && noFiles.MatchString(tsconfig):
		typecheck = exec + " tsc -b --noEmit"
	case Exists(root, "tsconfig.json"):
		typecheck = exec + " tsc --noEmit"
	}
	if typecheck != "" {
		cs = append(cs, config.Check{Name: "typecheck", Cmd: typecheck})
	}
	if t := pkg.Scripts["test"]; t != "" && !strings.Contains(t, "no test specified") {
		cs = append(cs, config.Check{Name: "test", Cmd: run + " test"})
	}
	return cs
}

func manager(root string) (run, exec string) {
	switch {
	case Exists(root, "pnpm-lock.yaml"):
		return "pnpm run", "pnpm exec"
	case Exists(root, "yarn.lock"):
		return "yarn run", "yarn run"
	case Exists(root, "bun.lock"), Exists(root, "bun.lockb"):
		return "bun run", "bun run" // bunx downloads what is not installed
	}
	return "npm run", "npx --no-install" // without it, `npx tsc` can run a package that is not TypeScript
}

// Locked is a folder where an install starts.
func Locked(root string) bool {
	return hasAny(root, "pnpm-lock.yaml", "yarn.lock", "bun.lock", "bun.lockb", "package-lock.json")
}

// InstallCmd is the install that matches the lockfile.
func InstallCmd(root string) string {
	switch {
	case Exists(root, "pnpm-lock.yaml"):
		return "pnpm install --frozen-lockfile"
	case Exists(root, "yarn.lock") && Exists(root, ".yarnrc.yml"):
		return "yarn install --immutable"
	case Exists(root, "yarn.lock"):
		return "yarn install --frozen-lockfile"
	case Exists(root, "bun.lock"), Exists(root, "bun.lockb"):
		return "bun install"
	case Exists(root, "package-lock.json"):
		return "npm ci"
	}
	return "npm install"
}

func golang(root string) []config.Check {
	if !Exists(root, "go.mod") {
		return nil
	}
	lint := "go vet ./..."
	if hasAny(root, ".golangci.yml", ".golangci.yaml", ".golangci.toml") {
		lint = "golangci-lint run ./..."
	}
	return []config.Check{{Name: "lint", Cmd: lint}, {Name: "test", Cmd: "go test ./..."}}
}

func rust(root string) []config.Check {
	if !Exists(root, "Cargo.toml") {
		return nil
	}
	return []config.Check{
		{Name: "lint", Cmd: "cargo clippy --all-targets -- -D warnings"},
		{Name: "test", Cmd: "cargo test"},
	}
}

func python(root string) (cs []config.Check) {
	project := Read(root, "pyproject.toml")
	prefix := ""
	if Exists(root, "uv.lock") {
		prefix = "uv run "
	}
	if strings.Contains(project, "ruff") || hasAny(root, "ruff.toml", ".ruff.toml") {
		cs = append(cs, config.Check{Name: "lint", Cmd: prefix + "ruff check ."})
	}
	if strings.Contains(project, "[tool.mypy]") || Exists(root, "mypy.ini") {
		cs = append(cs, config.Check{Name: "typecheck", Cmd: prefix + "mypy ."})
	}
	if strings.Contains(project, "pytest") || Exists(root, "pytest.ini") {
		cs = append(cs, config.Check{Name: "test", Cmd: prefix + "pytest"})
	}
	return cs
}

func swift(root string) (cs []config.Check) {
	if hasAny(root, ".swiftlint.yml", ".swiftlint.yaml") {
		cs = append(cs, config.Check{Name: "lint", Cmd: "swiftlint lint --quiet --strict"})
	}
	if Exists(root, "Package.swift") {
		cs = append(cs, config.Check{Name: "typecheck", Cmd: "swift build"}, config.Check{Name: "test", Cmd: "swift test"})
	}
	return cs
}

var (
	script = regexp.MustCompile(`\.(sh|bash)$`)
	source = regexp.MustCompile(`\.(swift|go|rs|py|ts|tsx|js|jsx|mjs|cjs|astro|vue|svelte|kt|java|c|cpp|cs|rb|php|dart)$`)
)

// IsCode is true for a source file of any language, shell too.
func IsCode(f string) bool { return script.MatchString(f) || source.MatchString(f) }

// shell counts only when it is the project: an app with two helper scripts is not one.
func shell(root string) []config.Check {
	files, err := gitx.Files(root, "ls-files", "-z")
	scripts, code := 0, 0
	for _, f := range files {
		if script.MatchString(f) {
			scripts++
		} else if IsCode(f) {
			code++
		}
	}
	if err != nil || scripts == 0 || code > scripts {
		return nil
	}
	return []config.Check{{Name: "lint", Cmd: "git ls-files -z '*.sh' | xargs -0 shellcheck"}}
}

func hasAny(root string, names ...string) bool {
	for _, n := range names {
		if Exists(root, n) {
			return true
		}
	}
	return false
}
