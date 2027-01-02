package rules

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dPeluChe/repokit/internal/config"
)

func TestCodeLines(t *testing.T) {
	for file, c := range map[string]struct {
		text string
		want int
	}{
		"a.ts":                {"// one\nconst a = 1\n\n/* two\n three */\nconst b = 2 // c\n/** x */\n", 2},
		"a.py":                {"\"\"\"doc\nmore\n\"\"\"\n# c\nx = 1\n'''one'''\n", 1},
		"a.sql":               {"-- c\nselect 1;\n/* x */\n", 1},
		"a.sh":                {"#!/bin/sh\n# c\necho // x\n", 1},
		"Dockerfile":          {"# c\nFROM x\n", 1},
		"api/Dockerfile.prod": {"# c\nFROM x\n", 1},
		"api.Dockerfile":      {"# c\nFROM x\n", 1},
		"Containerfile":       {"# c\nFROM x\n", 1},
		"Makefile.local":      {"# c\nall:\n", 1},
		"scripts/deploy":      {"#!/usr/bin/env bash\n# c\nls\n", 1},
		"scripts/serve":       {"#!/usr/bin/env node\n// c\n/* d\ne */\n#x()\nrun()\n", 2},
		"scripts/load":        {"#!/usr/bin/env python3\n\"\"\"a\nb\"\"\"\n# c\nrun()\n", 1},
		".gitignore":          {"# c\ndist\n", 1},
		"Jenkinsfile":         {"// c\n# d\n", 1},
		"main.tf":             {"# c\n// d\nx = 1\n", 1},
		"src/dockerfile.ts":   {"// c\n// d\n#x = 1\n", 1},
		"a.html":              {"<!-- a\n b -->\n<p></p>\n", 1},
	} {
		if got := codeLines(file, c.text); got != c.want {
			t.Errorf("%s: %d, want %d", file, got, c.want)
		}
	}
}

func kinds(diff string) string {
	var ks []string
	for _, l := range Bar("", diff) {
		ks = append(ks, l.Kind)
	}
	return strings.Join(ks, " ")
}

func diffOf(file string, lines ...string) string {
	return "diff --git a/" + file + " b/" + file + "\n--- a/" + file + "\n+++ b/" + file + "\n" + hunkOf(lines)
}

func hunkOf(lines []string) string {
	all := "\n" + strings.Join(lines, "\n") + "\n"
	return fmt.Sprintf("@@ -1,%d +1,%d @@", strings.Count(all, "\n-"), strings.Count(all, "\n+")) + all
}

func goneOf(file string, lines ...string) string {
	return "--- a/" + file + "\n+++ /dev/null\n" + hunkOf(lines)
}

func TestBar(t *testing.T) {
	for _, c := range []struct {
		file  string
		lines []string
		want  string
	}{
		{"src/a.ts", []string{"+// eslint-disable-next-line no-console"}, "suppression"},
		{"src/a.ts", []string{"+// eslint-disable-next-line no-alert -- legacy widget"}, "suppression-reasoned"},
		{"a.go", []string{"+x() //nolint:errcheck // closing a reader"}, "suppression-reasoned"},
		{"a.go", []string{"+x() //nolint"}, "suppression"},
		{"a.sh", []string{"+# shellcheck disable=SC2086  # words are split on purpose"}, "suppression-reasoned"},
		{"a.py", []string{"+import x  # noqa"}, "suppression"},
		{"src/a.ts", []string{"+export const b = (x: unknown) => x as any;"}, "any"},
		{"src/a.ts", []string{"+  // not a boundary: any process reads it", "+ * takes: any value", "+const u = 'https://x/y' as any"}, "any"},
		{"a.py", []string{"+except Exception:  # noqa: BLE001  the next run retries"}, "suppression-reasoned"},
		{"a.py", []string{"+import x  # noqa: E402"}, "suppression"},
		{"a.rs", []string{"+#[allow(dead_code)] // used on Windows"}, "suppression-reasoned"},
		{"a.rs", []string{"+#[allow(dead_code)]"}, "suppression"},
		{"Makefile", []string{"+	xcrun simctl shutdown x 2>/dev/null || true"}, ""},
		{"Makefile", []string{"+	npm run lint || true"}, "gate-softened"},
		{"src/a.d.ts", []string{"+declare const x: any"}, ""},
		{"src/a.py", []string{"+x: any = 1"}, ""},
		{"tests/a.test.ts", []string{"+test.skip(\"a\", () => {"}, "test-skipped"},
		{"a_test.go", []string{"+	t.Skip(\"later\")"}, "test-skipped"},
		{"LoginTests.java", []string{"+  var names = users.stream().skip(1).toList();"}, ""},
		{"LoginTests.java", []string{"+  @Disabled"}, "test-skipped"},
		{"LoginTests.java", []string{"+  // @Disabled(\"flake\")", "+   * @Disabled"}, ""},
		{"tests/test_a.py", []string{"+    # @pytest.mark.skip(reason='no broker')"}, ""},
		{"tests/test_a.py", []string{"+@pytest.mark.skip(reason='no broker')"}, "test-skipped"},
		{"tests/a.test.ts", []string{"+  // it.skip('x', f)"}, ""},
		{"src/a.rs", []string{"+    #[ignore]"}, "test-skipped"},
		{"integrationTests/page.ts", []string{"+  return db.query.users().skip(10).limit(10)"}, ""},
		{"tests/a.spec.ts", []string{"+test.describe.only('cart', () => {"}, "test-skipped"},
		{"tests/a.test.ts", []string{"+it.skip.each([1])('x', f)"}, "test-skipped"},
		{"tests/a.test.ts", []string{"+  xit('x', f)"}, "test-skipped"},
		{"src/db.ts", []string{"+export const page = (q) => q.skip(10).limit(5);"}, ""},
		{"tests/a.test.ts", []string{"-  expect(a).toBe(1)", "-  expect(a).toBe(2)", "-  expect(a).toBe(3)"}, "assertions-lost"},
		{"tests/a.test.ts", []string{"-  expect(a).toBe(1)", "-  expect(a).toBe(2)", "-  expect(a).toBe(3)", "+  expect(b).toBe(3)"}, ""},
		{"vitest.config.ts", []string{"-  lines: 80,", "+  lines: 70,"}, "threshold"},
		{"vitest.config.ts", []string{"-  lines: 70,", "+  lines: 80,"}, ""},
		{".repokit.yml", []string{"-  file_lines: 500", "+  file_lines: 900"}, "threshold"},
		{".golangci.yml", []string{"-    max-complexity: 10", "+    max-complexity: 25"}, "threshold"},
		{"package.json", []string{`-    "branches": 80`, `+    "branches": 60`}, "threshold"},
		{"compose.yaml", []string{"-    mem_limit: 256m", "+    mem_limit: 512m"}, ""},
		{"k8s/job.yml", []string{"-  args: --cov-fail-under=80", "+  args: --cov-fail-under=50"}, "threshold"},
		{".pre-commit-config.yaml", []string{"-        entry: pytest --cov-fail-under=80", "+        entry: pytest --cov-fail-under=50"}, "threshold"},
		{".buildkite/pipeline.yml", []string{`-    command: "eslint src --max-depth 3"`, `+    command: "eslint src --max-depth 8"`}, "threshold"},
		{".gitlab-ci.yml", []string{"-  MAX_LINT_ERRORS: 0", "+  MAX_LINT_ERRORS: 40"}, "threshold"},
		{"Makefile", []string{"-\tpytest --cov-fail-under=80  # needs pytest-cov>=5.0", "+\tpytest --cov-fail-under=50  # needs pytest-cov>=5.0"}, "threshold"},
		{"agents/writer.yaml", []string{"-max_tokens: 500", "+max_tokens: 800"}, ""},
		{"package.json", []string{`-    "express-rate-limit": "^7.1.0",`, `+    "express-rate-limit": "^8.0.0",`}, ""},
		{"package.json", []string{`-    "@capacitor/core": "^6",`, `+    "@capacitor/core": "^7",`}, ""},
		{"pyproject.toml", []string{`-  "limits>=3.1",`, `+  "limits>=4.0",`}, ""},
		{"compose.yml", []string{"-port: 8080", "-timeout-minutes: 30", "+port: 3000", "+timeout-minutes: 15"}, ""},
		{"eslint.config.js", []string{`-  "no-console": "error",`, `+  "no-console": "off",`}, "rule-weakened"},
		{"eslint.config.js", []string{`-  eqeqeq: "error",`, `+  eqeqeq: "warn",`}, "rule-weakened"},
		{"eslint.config.js", []string{`-  "no-console": ["error", { allow: ["warn"] }],`, `+  "no-console": ["off", { allow: ["warn"] }],`}, "rule-weakened"},
		{"eslint.config.js", []string{`-  "no-console": "warn",`, `+  "no-console": "error",`}, ""},
		{"eslint.config.js", []string{`-module.exports=[{rules:{'no-undef':'error'}}]`, `+module.exports=[{rules:{'no-undef':'off'}}]`}, "rule-weakened"},
		{"eslint.config.js", []string{`-  rules: { a: "error", "b/c": ["warn", { x: 1 }] },`, `+  rules: { a: "error", "b/c": ["off", { x: 1 }] },`}, "rule-weakened"},
		{"eslint.config.js", []string{`-  rules: { a: "warn", b: "off" },`, `+  rules: { a: "error", b: "off", c: "off" },`}, ""},
		{"eslint.config.js", []string{`-  [{ rules: { a: "off" } }, { files: x, rules: { a: "error" } }]`, `+  [{ rules: { a: "off" } }, { files: y, rules: { a: "error" } }]`}, ""},
		{"eslint.config.js", []string{`-  a: "error",`, `-  a: "off",`, `+  a: "off",`, `+  a: "off",`}, "rule-weakened"},
		{"eslint.config.js", []string{`-  rules: { eqeqeq: 2, "no-console": "error" },`, `+  rules: { eqeqeq: 0, "no-console": "error" },`}, "rule-weakened"},
		{"vite.config.ts", []string{"-  test: { workers: 2 },", "+  test: { workers: 1 },"}, ""},
		{"tsconfig.json", []string{`+  "strict": false,`}, "loosened"},
		{".github/workflows/ci.yml", []string{"+        continue-on-error: true"}, "gate-softened"},
		{"package.json", []string{`-  "lint": "eslint . --max-warnings 0"`, `+  "lint": "eslint ."`}, "gate-softened"},
		{"package.json", []string{`-  "lint": "eslint . --max-warnings 0"`, `+  "lint": "eslint src --max-warnings 0"`}, ""},
		{"release.sh", []string{"+git push --no-verify"}, "gate-softened"},
		{"src/a.ts", []string{"--- old", "+++ i", "+// eslint-disable-next-line"}, "suppression"}, // code, not names of files
		{"release.sh", []string{"+rm x || true"}, ""},
		{"docs/RULES.md", []string{"+Never add eslint-disable or test.skip( here"}, ""},
	} {
		if got := kinds(diffOf(c.file, c.lines...)); got != c.want {
			t.Errorf("%s %v: %q, want %q", c.file, c.lines, got, c.want)
		}
	}
	if got := Bar("", goneOf("tests/b.test.ts", "-test()")); len(got) != 1 || got[0].Kind != "test-deleted" || got[0].File != "tests/b.test.ts" {
		t.Errorf("deleted test: %v", got)
	}
	// the same key in another block is another setting
	two := diffOf("vitest.config.ts", "-  lines: 80,") + "@@ -9 +9 @@\n+  lines: 10,\n"
	if got := kinds(two); got != "" {
		t.Errorf("across blocks: %q", got)
	}
	if got := Bar("", diffOf("src/a.ts", "+a", "+let x: any")); got[0].Line != 2 {
		t.Errorf("line: %v", got)
	}
}

// file-size asks to split a long file, and this rule blocked the split.
func TestMoved(t *testing.T) {
	const one, two, three, four, five, six = "\tt.Error(1)", "\tt.Error(2)", "\tt.Error(3)", "\tt.Error(4)", "\tt.Error(5)", "\tt.Error(6)"
	all := func(sign, file string) string { return diffOf(file, sign+one, sign+two, sign+three) }
	left := all("-", "a_test.go")
	gone := goneOf("a_test.go", "-func TestA(t *testing.T) {", "-"+one)
	each := goneOf("a.test.ts", "-test.each([[1], [2]])('adds', (n) => {", "-  expect(add(n)).toBe(n + 1)")
	for name, c := range map[string]struct{ diff, want string }{
		"to two files":             {left + diffOf("b_test.go", "+"+one, "+"+two) + diffOf("c_test.go", "+\t"+three), ""},
		"the new file comes first": {all("+", "A_test.go") + left, ""},
		"others in their place":    {left + diffOf("b_test.go", "+"+four, "+"+five, "+"+six), "assertions-lost a_test.go"},
		"to code that is no test":  {left + all("+", "b.go"), "assertions-lost a_test.go"},
		"one copy for two files":   {left + all("-", "b_test.go") + all("+", "c_test.go"), "assertions-lost b_test.go"},
		"they hide no other loss":  {left + diffOf("b_test.go", "+"+one, "+"+two, "+"+three, "-"+four, "-"+five, "-"+six), "assertions-lost b_test.go"},
		"the old file is gone":     {gone + diffOf("b_test.go", "+func TestA(t *testing.T) {", "+"+one), "test-deleted a_test.go"},
		"gone, and another loss":   {goneOf("d_test.go", "-"+one) + diffOf("n_test.go", "+"+one) + diffOf("s_test.go", "-"+one, "-"+one, "-"+one), "test-deleted d_test.go, assertions-lost s_test.go"},
		"the first lost most":      {diffOf("a_test.go", "-"+one, "-"+one, "-"+one) + diffOf("n_test.go", "+"+one) + diffOf("z_test.go", "-"+one), "assertions-lost a_test.go"},
		"the last lost most":       {diffOf("a_test.go", "-"+one) + diffOf("n_test.go", "+"+one) + diffOf("z_test.go", "-"+one, "-"+one, "-"+one), "assertions-lost z_test.go"},
		"gone with a skipped test": {goneOf("a_test.go", "-\tt.Skip(1)") + diffOf("b_test.go", "+\tt.Skip(1)"), "test-deleted a_test.go"},
		"gone with two cases":      {each + diffOf("b.test.ts", "+  const n = 1", "+  expect(add(n)).toBe(n + 1)"), "test-deleted a.test.ts"},
		"any and nolint":           {diffOf("b.ts", "+let x: any") + goneOf("a.ts", "-  let x: any") + diffOf("a.go", "-x() //nolint") + diffOf("b.go", "+x() //nolint"), ""},
		"a skipped test":           {diffOf("a_test.go", "-\tt.Skip(1)") + diffOf("b_test.go", "+\tt.Skip(1)"), ""},
		"any, and one more":        {diffOf("a.ts", "-let x: any") + diffOf("b.ts", "+let x: any", "+let x: any"), "any b.ts"},
		"any that a doc named":     {diffOf("a.md", "-let x: any") + diffOf("b.ts", "+let x: any"), "any b.ts"},
		"skipped on the way":       {diffOf("a.test.ts", `-it("x", f)`) + diffOf("b.test.ts", `+it.skip("x", f)`), "test-skipped b.test.ts"},
	} {
		var got []string
		for _, l := range Bar("", c.diff) {
			got = append(got, l.Kind+" "+l.File)
		}
		if strings.Join(got, ", ") != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	rust := diffOf("a_test.rs", "-#[test]") + diffOf("n_test.rs", "+#[test]", "+#[test]") + goneOf("z_test.rs", "-#[test]", "-#[test]")
	if n, where := FewerTests(rust); n != 1 || len(where) != 1 || where[0] != "a_test.rs  1 fewer" {
		t.Errorf("a deleted file takes its copies first: %d %v", n, where)
	}
	if n, where := FewerTests(gone + diffOf("b_test.go", "+func TestA(t *testing.T) {") + diffOf("c_test.go", "-func TestC(t *testing.T) {")); n != 1 || len(where) != 1 || where[0] != "c_test.go  1 fewer" {
		t.Errorf("fewer tests: %d %v", n, where)
	}
}

func TestConfigWeakened(t *testing.T) {
	parse := func(s string) *config.Config {
		c, err := config.Parse([]byte(s), "dev")
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	before := parse("checks: {lint: a, test: b, build: c}\ncommit: [lint]\npush: [lint, test]")
	after := parse("checks: {lint: a, test: echo, extra: d}\ncommit: []\npush: [lint, extra]\noff: [docs]")
	var got []string
	for _, l := range ConfigWeakened(before, after) {
		got = append(got, l.Text)
	}
	want := []string{"check test changed, it was: b", "check build removed", "lint no longer runs on commit", "test no longer runs on push", "rule docs turned off"}
	if !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	for _, c := range []struct{ before, after, want string }{
		{"Packages/X/**", "{Packages/X/**,Makefile}", ""},
		{"{a/**,b.ts}", "{b.ts,c,a/**}", ""},
		{"src/ui/*.ts", "src/**", ""},
		{"src/ui/", "./src/", ""},
		{"src/a.ts", "{src/}", "check x may run for fewer files, its `when` was: src/a.ts"}, // inside braces it takes nothing
		{"src/**", "**", ""},
		{"src/**", "", ""},
		{"", "**", ""},
		{"", "src/**", "check x may run for fewer files, its `when` was: every file"},
		{"{a,b}", "a", "check x may run for fewer files, its `when` was: {a,b}"},
		{"src2/**", "src/**", "check x may run for fewer files, its `when` was: src2/**"},
		{"srcs/**", "src**", "check x may run for fewer files, its `when` was: srcs/**"},
		{"**/*.md", "", "check x may run for fewer files, its `when` was: **/*.md"},                   // a push of only docs skips it now
		{`{a\,b}`, `{a\,x\\,b}`, `check x may run for fewer files, its ` + "`when` was: " + `{a\,b}`}, // an escaped comma does not split
		{"src/{x/y}", "src/{x/**", "check x may run for fewer files, its `when` was: src/{x/y}"},      // the second is broken: it takes nothing
		{"src/{a,b}/[cd].ts", "src/**", ""},
		{"{[a,b],c}", "{[a,x,b],c}", "check x may run for fewer files, its `when` was: {[a,b],c}"},
		{"{a,b}/**", "a/**", "check x may run for fewer files, its `when` was: {a,b}/**"},
	} {
		one := func(when string) *config.Config {
			return &config.Config{Checks: config.Checks{{Name: "x", Cmd: "make", When: when}}}
		}
		text := ""
		for _, l := range ConfigWeakened(one(c.before), one(c.after)) {
			text += l.Text
		}
		if text != c.want {
			t.Errorf("%q to %q: %q", c.before, c.after, text)
		}
	}
	if ConfigWeakened(nil, after) != nil || ConfigWeakened(before, before) != nil || len(ConfigWeakened(before, nil)) != 1 {
		t.Error("new, same or deleted config")
	}
}

func TestConfigBlocksLess(t *testing.T) {
	strict := &config.Config{Block: []string{"orphans", "file-size"}, CI: config.CI{Runners: []string{"x"}}}
	got := fmt.Sprint(ConfigWeakened(strict, &config.Config{Limits: config.Limits{Enforce: true}, Off: []string{"orphans"}}))
	if strings.Contains(got, "fails the gate") || !strings.Contains(got, "rule orphans turned off") || !strings.Contains(got, "`ci.runners` list is gone") {
		t.Error(got)
	}
	if got := fmt.Sprint(ConfigWeakened(strict, &config.Config{Block: []string{"orphans"}, CI: config.CI{Runners: []string{"y"}}})); !strings.Contains(got, "file-size no longer fails the gate") || !strings.Contains(got, "now lets a job run on y") {
		t.Error(got)
	}
	on := func(l ...string) *config.Config { return &config.Config{CI: config.CI{Runners: l}} }
	if got := ConfigWeakened(on("x", "z"), on("X")); len(got) > 0 {
		t.Error("fewer runners is stricter", got)
	}
	if got := ConfigWeakened(on("x"), on("x", "ubuntu-latest")); len(got) != 1 || len(ConfigWeakened(on(), on("x"))) > 0 {
		t.Error(got)
	}
}

func TestNewLines(t *testing.T) {
	const diff = "+++ b/a.md\n@@ -1,0 +2,2 @@\n+++ b/not-a-file\n+two\n@@ -9 +11 @@\n-old\n+three\n+++ b/b.md\n@@ -1 +0,0 @@\n-gone\n"
	var got []string
	for l := range newLines(diff) {
		got = append(got, fmt.Sprintf("%s:%d %s", l.File, l.Line, l.Text))
	}
	if want := "a.md:2 ++ b/not-a-file|a.md:3 two|a.md:11 three"; strings.Join(got, "|") != want {
		t.Errorf("%q", got)
	}
}

func TestConfigWithoutItsOnly(t *testing.T) {
	list, none := &config.Config{Only: []string{"docs/**"}}, &config.Config{}
	if got := ConfigWeakened(list, none); len(got) != 1 || !strings.Contains(got[0].Text, "`only`") {
		t.Errorf("gone: %v", got)
	}
	if got := ConfigWeakened(list, &config.Config{Only: []string{"docs/**", "a.md"}}); len(got) != 0 {
		t.Errorf("one more: %v", got)
	}
}

func TestRenamedOutOfTheSuite(t *testing.T) {
	move := func(from, to string) string {
		return "diff --git a/" + from + " b/" + to + "\nsimilarity index 100%\nrename from " + from + "\nrename to " + to + "\n"
	}
	if got := kinds(move("src/a.test.ts", "src/a.old.ts")); got != "test-deleted" {
		t.Errorf("out: %q", got)
	}
	if got := kinds(move("src/a.test.ts", "tests/a.test.ts") + move("src/a.ts", "src/b.ts")); got != "" {
		t.Errorf("moved: %q", got)
	}
}

// An API described with schemas had one called `any`, and each use of it blocked the gate.
func TestAnyOfTheFile(t *testing.T) {
	root := t.TempDir()
	lines := []string{"+  detail: any,", "+  payload: any", "+  any: () => schema,", "+  f: any()", "+  x: any) {", "+  const y: any = 1", "+  z(a as any, { b: any })"}
	for head, want := range map[string]int{
		"import {\n  str,\n  any,\n} from './schema'\n": 3,
		"export const any: Schema = {}\n":               3,
		"import type { Many } from 'x'\n":               6,
	} {
		if err := os.WriteFile(filepath.Join(root, "a.ts"), []byte(head), 0o644); err != nil {
			t.Fatal(err)
		}
		if got, _ := Weaker(root, "", nil, "HEAD", diffOf("a.ts", lines...)); len(got) != want {
			t.Errorf("%q: %v", head, got)
		}
	}
}

// Two long tests were split, and the setup that each one repeated went to one file.
func TestSharedSetup(t *testing.T) {
	root := t.TempDir()
	move := func(signs, file string) string {
		return diffOf(file, signs+"assert.ok(1)", signs+"assert.ok(2)", signs+"assert.ok(3)")
	}
	two := move("-", "a.test.ts") + move("-", "b.test.ts")
	for _, c := range []struct{ file, text, diff, want string }{
		{"test/people.ts", "// it (the space) has users as `${name}@test.dev`\nexport const join = () => re.test(x)", two, ""},
		{"test/people.ts", "export const join = 1", move("-", "a.test.ts") + two, "a.test.ts"},
		{"test/people.ts", "it('joins', () => {})", two, "b.test.ts"},
		{"test/people.ts", "it.each([1])('joins', () => {})", two, "b.test.ts"},
		{"test/people.ts", "it.each`a|b`('joins', () => {})", two, "b.test.ts"},
		{"src/people.ts", "export const join = 1", two, "a.test.ts b.test.ts"},
		{"tests/common/mod.rs", "pub fn join() {}", two, ""},
		{"tests/common/mod.rs", "#[tokio::test]\nasync fn joins() {}", two, "b.test.ts"},
		{"tests/api.rs", "mod common;", two, "b.test.ts"}, // Cargo runs it
		{"tests/conftest.py", "def join(): pass", two, ""},
		{"tests/people.py", "class PeopleTest(TestCase):", two, "b.test.ts"},
		{"test/help.go", "func join(t *testing.T) {}", two, ""},
		{"fuzz_test.go", "func FuzzJoin(f *testing.F) {}", two, "b.test.ts"},
		{"help.test.js", "runner('joins', () => {})", two, "b.test.ts"}, // the name is enough
		{"test/people.js", "QUnit.test('joins', (assert) => {})", two, "b.test.ts"},
		{"tests/people.zig", "fn join() {}", two, "b.test.ts"}, // no way to know
	} {
		file := filepath.Join(root, c.file)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(c.text), 0o644); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, l := range Bar(root, c.diff+move("+", c.file)) {
			got = append(got, l.File)
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("%s, %s: %q, want %q", c.file, c.text, got, c.want)
		}
	}
}
